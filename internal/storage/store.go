package storage

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)
	versionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,63}$`)
	ErrInvalidPath = errors.New("invalid storage path")
	ErrTooLarge = errors.New("file exceeds the configured per-file limit")
	ErrIndexMissing = errors.New("index.html is required before publishing")
)

type Store struct {
	root string
	maxFileBytes int64
	mu sync.RWMutex
}

func Open(root string, maxFileBytes int64) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("storage root is required")
	}
	if maxFileBytes <= 0 {
		maxFileBytes = 10 << 20
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	return &Store{root: resolved, maxFileBytes: maxFileBytes}, nil
}

func (s *Store) Put(site, version, relative string, src io.Reader) (int64, error) {
	if !validSite(site) || !validVersion(version) {
		return 0, ErrInvalidPath
	}
	clean, err := cleanRelative(relative)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	directory := filepath.Join(s.root, site, version, filepath.Dir(filepath.FromSlash(clean)))
	if err := os.MkdirAll(directory, 0700); err != nil {
		return 0, fmt.Errorf("create site directory: %w", err)
	}
	if err := s.ensureInsideRoot(directory); err != nil {
		return 0, err
	}
	target := filepath.Join(directory, filepath.Base(filepath.FromSlash(clean)))
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return 0, ErrInvalidPath
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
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
	if err := os.Rename(tmpName, target); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) Publish(site, version string) error {
	if !validSite(site) || !validVersion(version) {
		return ErrInvalidPath
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	index := filepath.Join(s.root, site, version, "index.html")
	resolved, err := filepath.EvalSymlinks(index)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return ErrIndexMissing }
		return err
	}
	if err := s.ensureInsideRoot(resolved); err != nil { return err }
	info, err := os.Stat(resolved)
	if err != nil { return err }
	if !info.Mode().IsRegular() { return ErrIndexMissing }

	siteDir := filepath.Join(s.root, site)
	tmp, err := os.CreateTemp(siteDir, ".active-version-*")
	if err != nil { return err }
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return err }
	if _, err := io.WriteString(tmp, version+"\n"); err != nil { _ = tmp.Close(); return err }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	return os.Rename(name, filepath.Join(siteDir, ".active-version"))
}

func (s *Store) ActiveVersion(site string) (string, error) {
	if !validSite(site) { return "", ErrInvalidPath }
	data, err := os.ReadFile(filepath.Join(s.root, site, ".active-version"))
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
	version, err := s.ActiveVersion(site)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	file := filepath.Join(s.root, site, version, filepath.FromSlash(clean))
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.ensureInsideRoot(resolved); err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(resolved)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if info.IsDir() {
		file = filepath.Join(file, "index.html")
		resolved, err = filepath.EvalSymlinks(file)
		if err != nil || s.ensureInsideRoot(resolved) != nil {
			http.NotFound(w, r)
			return
		}
		info, err = os.Stat(resolved)
		if err != nil { http.NotFound(w, r); return }
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	handle, err := os.Open(resolved)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer handle.Close()

	contentType := mime.TypeByExtension(filepath.Ext(resolved))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=60")
	http.ServeContent(w, r, path.Base(resolved), info.ModTime(), handle)
}

func (s *Store) ensureInsideRoot(candidate string) error {
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil { return err }
	relative, err := filepath.Rel(s.root, resolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ErrInvalidPath
	}
	return nil
}

func validSite(site string) bool { return slugPattern.MatchString(site) }
func validVersion(version string) bool { return versionPattern.MatchString(version) }

func cleanRelative(value string) (string, error) {
	if value == "" || len(value) > 240 || strings.ContainsRune(value, 0) || strings.Contains(value, "\\") || strings.HasPrefix(value, "/") {
		return "", ErrInvalidPath
	}
	clean := path.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrInvalidPath
	}
	for _, segment := range strings.Split(clean, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", ErrInvalidPath
		}
	}
	return clean, nil
}

var _ = time.Time{}
