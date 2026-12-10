package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)
	versionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,63}$`)
	ErrInvalidPath = errors.New("invalid storage path")
	ErrTooLarge = errors.New("file exceeds the configured per-file limit")
	ErrIndexMissing = errors.New("index.html is required before publishing")
	ErrQuotaExceeded = errors.New("provider storage quota exceeded")
)

type Store struct {
	root string
	maxFileBytes int64
	maxStorageBytes int64
	usedBytes int64
	mu sync.RWMutex
}

func Open(root string, maxFileBytes int64) (*Store, error) {
	return OpenWithLimits(root, maxFileBytes, 10<<30)
}

func OpenWithLimits(root string, maxFileBytes, maxStorageBytes int64) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("storage root is required")
	}
	if maxFileBytes <= 0 { maxFileBytes = 10 << 20 }
	if maxStorageBytes <= 0 { maxStorageBytes = 10 << 30 }
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	used, err := diskUsage(resolved)
	if err != nil { return nil, fmt.Errorf("inspect provider storage usage: %w", err) }
	return &Store{root: resolved, maxFileBytes: maxFileBytes, maxStorageBytes: maxStorageBytes, usedBytes: used}, nil
}

func diskUsage(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if entry.Type()&os.ModeSymlink != 0 { return nil }
		if entry.IsDir() { return nil }
		info, err := entry.Info()
		if err != nil { return err }
		if info.Mode().IsRegular() { total += info.Size() }
		return nil
	})
	return total, err
}

func (s *Store) Put(ctx context.Context, site, version, relative, contentType string, src io.Reader) (int64, error) {
	if err := ctx.Err(); err != nil { return 0, err }
	if !validSite(site) || !validVersion(version) {
		return 0, ErrInvalidPath
	}
	clean, err := cleanRelative(relative)
	if err != nil {
		return 0, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	siteDir := filepath.Join(s.root, site)
	if err := os.MkdirAll(siteDir, 0700); err != nil {
		return 0, fmt.Errorf("create site directory: %w", err)
	}
	if err := rejectSymlink(siteDir); err != nil {
		return 0, err
	}
	versionDir := filepath.Join(siteDir, version)
	if err := os.MkdirAll(versionDir, 0700); err != nil {
		return 0, fmt.Errorf("create version directory: %w", err)
	}
	if err := rejectSymlink(versionDir); err != nil {
		return 0, err
	}

	directory := versionDir
	directoryPart := filepath.ToSlash(filepath.Dir(filepath.FromSlash(clean)))
	if directoryPart != "." {
		for _, segment := range strings.Split(directoryPart, "/") {
			directory = filepath.Join(directory, segment)
			if err := os.Mkdir(directory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return 0, fmt.Errorf("create site directory: %w", err)
			}
			if err := rejectSymlink(directory); err != nil {
				return 0, err
			}
		}
	}
	if err := ensureWithin(directory, versionDir); err != nil {
		return 0, err
	}
	target := filepath.Join(directory, filepath.Base(filepath.FromSlash(clean)))
	if err := rejectSymlink(target); err != nil {
		return 0, err
	}

	tmp, err := os.CreateTemp(directory, ".cheesex-upload-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return 0, err
	}
	n, copyErr := io.Copy(tmp, io.LimitReader(src, s.maxFileBytes+1))
	if copyErr != nil {
		_ = tmp.Close()
		return 0, copyErr
	}
	if n > s.maxFileBytes {
		_ = tmp.Close()
		return 0, ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	previousSize := int64(0)
	if existing, err := os.Stat(target); err == nil && existing.Mode().IsRegular() {
		previousSize = existing.Size()
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if s.usedBytes-previousSize+n > s.maxStorageBytes {
		return 0, ErrQuotaExceeded
	}
	if err := replaceFile(tmpName, target); err != nil {
		return 0, err
	}
	s.usedBytes = s.usedBytes - previousSize + n
	return n, nil
}

func (s *Store) Publish(ctx context.Context, site, version string) error {
	if err := ctx.Err(); err != nil { return err }
	if !validSite(site) || !validVersion(version) {
		return ErrInvalidPath
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	siteDir := filepath.Join(s.root, site)
	versionDir := filepath.Join(siteDir, version)
	if err := rejectSymlink(siteDir); err != nil { return err }
	if err := rejectSymlink(versionDir); err != nil { return err }
	index := filepath.Join(versionDir, "index.html")
	if err := ensureWithin(index, versionDir); err != nil {
		if errors.Is(err, os.ErrNotExist) { return ErrIndexMissing }
		return err
	}
	info, err := os.Stat(index)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return ErrIndexMissing }
		return err
	}
	if !info.Mode().IsRegular() { return ErrIndexMissing }

	tmp, err := os.CreateTemp(siteDir, ".active-version-*")
	if err != nil { return err }
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return err }
	if _, err := io.WriteString(tmp, version+"\n"); err != nil { _ = tmp.Close(); return err }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	return replaceFile(name, filepath.Join(siteDir, ".active-version"))
}

func (s *Store) ActiveVersion(ctx context.Context, site string) (string, error) {
	if err := ctx.Err(); err != nil { return "", err }
	if !validSite(site) { return "", ErrInvalidPath }
	siteDir := filepath.Join(s.root, site)
	if err := rejectSymlink(siteDir); err != nil { return "", err }
	activeFile := filepath.Join(siteDir, ".active-version")
	if err := rejectSymlink(activeFile); err != nil { return "", err }
	data, err := os.ReadFile(activeFile)
	if err != nil { return "", err }
	version := strings.TrimSpace(string(data))
	if !validVersion(version) { return "", ErrInvalidPath }
	return version, nil
}

func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/sites/"), "/", 2)
	if len(parts) == 0 || !validSite(parts[0]) {
		http.NotFound(w, r)
		return
	}
	site := parts[0]
	relative := "index.html"
	if len(parts) == 2 && parts[1] != "" {
		relative = parts[1]
	}
	clean, err := cleanRelative(relative)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, err := s.ActiveVersion(r.Context(), site)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	versionDir := filepath.Join(s.root, site, version)
	if err := rejectSymlink(versionDir); err != nil {
		http.NotFound(w, r)
		return
	}
	file := filepath.Join(versionDir, filepath.FromSlash(clean))
	if err := ensureWithin(file, versionDir); err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if info.IsDir() {
		file = filepath.Join(file, "index.html")
		if err := ensureWithin(file, versionDir); err != nil {
			http.NotFound(w, r)
			return
		}
		info, err = os.Stat(file)
		if err != nil { http.NotFound(w, r); return }
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	handle, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer handle.Close()

	contentType := mime.TypeByExtension(filepath.Ext(file))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=60")
	http.ServeContent(w, r, path.Base(file), info.ModTime(), handle)
}

func ensureWithin(candidate, base string) error {
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil { return err }
	resolvedCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil { return err }
	relative, err := filepath.Rel(resolvedBase, resolvedCandidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ErrInvalidPath
	}
	return nil
}

func rejectSymlink(filePath string) error {
	info, err := os.Lstat(filePath)
	if errors.Is(err, os.ErrNotExist) { return nil }
	if err != nil { return err }
	if info.Mode()&os.ModeSymlink != 0 { return ErrInvalidPath }
	return nil
}

func replaceFile(source, destination string) error {
	if err := os.Rename(source, destination); err == nil { return nil }
	// Windows does not replace an existing destination in all cases.
	if runtime.GOOS != "windows" {
		return os.Rename(source, destination)
	}
	if _, err := os.Stat(destination); err != nil { return os.Rename(source, destination) }
	if err := os.Remove(destination); err != nil { return err }
	return os.Rename(source, destination)
}

func validSite(site string) bool { return slugPattern.MatchString(site) }
func validVersion(version string) bool { return versionPattern.MatchString(version) }

func cleanRelative(value string) (string, error) {
	if value == "" || len(value) > 240 || strings.ContainsRune(value, 0) || strings.Contains(value, "\\") || strings.HasPrefix(value, "/") {
		return "", ErrInvalidPath
	}
	segments := strings.Split(value, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", ErrInvalidPath
		}
	}
	clean := path.Clean(value)
	if clean != value || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrInvalidPath
	}
	return clean, nil
}


var _ Backend = (*Store)(nil)
