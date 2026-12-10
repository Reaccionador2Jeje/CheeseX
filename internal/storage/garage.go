package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const defaultGarageRegion = "garage"

var (
	ErrGarageNotConfigured = errors.New("Garage storage is not configured")
	ErrGarageObjectMissing = errors.New("Garage object does not exist")
)

type GarageConfig struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
	MaxFileBytes int64
}

type GarageStore struct {
	client *minio.Client
	bucket string
	maxFileBytes int64
}

func GarageConfigFromEnv() (GarageConfig, error) {
	cfg := GarageConfig{
		Endpoint: os.Getenv("CHEESEX_GARAGE_ENDPOINT"),
		AccessKey: os.Getenv("CHEESEX_GARAGE_ACCESS_KEY"),
		SecretKey: os.Getenv("CHEESEX_GARAGE_SECRET_KEY"),
		Bucket: os.Getenv("CHEESEX_GARAGE_BUCKET"),
		Region: os.Getenv("CHEESEX_GARAGE_REGION"),
		MaxFileBytes: 10 << 20,
	}
	if raw := strings.TrimSpace(os.Getenv("CHEESEX_STORAGE_MAX_FILE_BYTES")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return GarageConfig{}, errors.New("CHEESEX_STORAGE_MAX_FILE_BYTES must be a positive integer")
		}
		cfg.MaxFileBytes = parsed
	}
	if cfg.Endpoint == "" || cfg.AccessKey == "" || cfg.SecretKey == "" || cfg.Bucket == "" {
		return GarageConfig{}, ErrGarageNotConfigured
	}
	if cfg.Region == "" {
		cfg.Region = defaultGarageRegion
	}
	return cfg, nil
}

func NewGarageFromEnv() (*GarageStore, error) {
	cfg, err := GarageConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return NewGarageStore(cfg)
}

func NewGarageStore(cfg GarageConfig) (*GarageStore, error) {
	endpoint, secure, err := parseGarageEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AccessKey) == "" || strings.TrimSpace(cfg.SecretKey) == "" {
		return nil, errors.New("Garage S3 access key and secret key are required")
	}
	if !validBucketName(cfg.Bucket) {
		return nil, errors.New("Garage bucket name must be a valid lowercase S3 bucket name")
	}
	if cfg.Region == "" {
		cfg.Region = defaultGarageRegion
	}
	if cfg.MaxFileBytes <= 0 {
		cfg.MaxFileBytes = 10 << 20
	}

	client, err := minio.New(endpoint, &minio.Options{
		Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: secure,
		Region: cfg.Region,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize Garage S3 client: %w", err)
	}
	client.SetAppInfo("CheeseX", "storage-v1")
	return &GarageStore{client: client, bucket: cfg.Bucket, maxFileBytes: cfg.MaxFileBytes}, nil
}

func parseGarageEndpoint(raw string) (string, bool, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", false, errors.New("CHEESEX_GARAGE_ENDPOINT must be an http:// or https:// URL")
	}
	if u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", false, errors.New("Garage endpoint must contain only the scheme and host, without credentials, path, query or fragment")
	}
	secure := u.Scheme == "https"
	hostname := strings.Trim(u.Hostname(), "[]")
	ip := net.ParseIP(hostname)
	loopback := hostname == "localhost" || (ip != nil && ip.IsLoopback())
	if !secure && !loopback {
		return "", false, errors.New("non-loopback Garage endpoints must use HTTPS to protect S3 credentials in transit")
	}
	return u.Host, secure, nil
}

func validBucketName(value string) bool {
	if len(value) < 3 || len(value) > 63 || strings.ToLower(value) != value {
		return false
	}
	isAlphaNumeric := func(r byte) bool {
		return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
	}
	if !isAlphaNumeric(value[0]) || !isAlphaNumeric(value[len(value)-1]) {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if !isAlphaNumeric(ch) && ch != '-' && ch != '.' {
			return false
		}
		if i > 0 {
			previous := value[i-1]
			if (ch == '.' && previous == '.') ||
				(ch == '.' && previous == '-') ||
				(ch == '-' && previous == '.') {
				return false
			}
		}
	}
	return true
}

func (s *GarageStore) Put(ctx context.Context, site, version, relativePath, contentType string, source io.Reader) (int64, error) {
	if s == nil || s.client == nil {
		return 0, ErrGarageNotConfigured
	}
	if !validSite(site) || !validVersion(version) {
		return 0, ErrInvalidPath
	}
	clean, err := cleanRelative(relativePath)
	if err != nil {
		return 0, err
	}
	data, err := io.ReadAll(io.LimitReader(source, s.maxFileBytes+1))
	if err != nil {
		return 0, fmt.Errorf("read static asset: %w", err)
	}
	if int64(len(data)) > s.maxFileBytes {
		return 0, ErrTooLarge
	}
	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(clean))
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if _, _, err := mime.ParseMediaType(contentType); err != nil {
		contentType = "application/octet-stream"
	}

	key := siteObjectKey(site, version, clean)
	_, err = s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return 0, fmt.Errorf("write object to Garage: %w", err)
	}
	return int64(len(data)), nil
}

func (s *GarageStore) Publish(ctx context.Context, site, version string) error {
	if s == nil || s.client == nil {
		return ErrGarageNotConfigured
	}
	if !validSite(site) || !validVersion(version) {
		return ErrInvalidPath
	}
	indexKey := siteObjectKey(site, version, "index.html")
	if _, err := s.client.StatObject(ctx, s.bucket, indexKey, minio.StatObjectOptions{}); err != nil {
		if isGarageMissing(err) {
			return ErrIndexMissing
		}
		return fmt.Errorf("verify site index in Garage: %w", err)
	}

	_, err := s.client.PutObject(ctx, s.bucket, activeVersionKey(site), strings.NewReader(version), int64(len(version)), minio.PutObjectOptions{
		ContentType: "text/plain; charset=utf-8",
	})
	if err != nil {
		return fmt.Errorf("publish site version in Garage: %w", err)
	}
	return nil
}

func (s *GarageStore) ActiveVersion(ctx context.Context, site string) (string, error) {
	if s == nil || s.client == nil {
		return "", ErrGarageNotConfigured
	}
	if !validSite(site) {
		return "", ErrInvalidPath
	}
	object, err := s.client.GetObject(ctx, s.bucket, activeVersionKey(site), minio.GetObjectOptions{})
	if err != nil {
		if isGarageMissing(err) {
			return "", ErrGarageObjectMissing
		}
		return "", fmt.Errorf("read active site version from Garage: %w", err)
	}
	defer object.Close()

	value, err := io.ReadAll(io.LimitReader(object, 66))
	if err != nil {
		if isGarageMissing(err) {
			return "", ErrGarageObjectMissing
		}
		return "", fmt.Errorf("read active site version from Garage: %w", err)
	}
	version := strings.TrimSpace(string(value))
	if len(version) > 64 || !validVersion(version) {
		return "", errors.New("Garage contains an invalid active site version marker")
	}
	return version, nil
}

func (s *GarageStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s == nil || s.client == nil {
		http.Error(w, "CheeseX Storage is not configured for Garage", http.StatusServiceUnavailable)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/sites/") {
		http.NotFound(w, r)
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
		if strings.HasSuffix(parts[1], "/") {
			relative += "index.html"
		}
	}
	clean, err := cleanRelative(relative)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, err := s.ActiveVersion(r.Context(), site)
	if err != nil {
		if errors.Is(err, ErrGarageObjectMissing) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "CheeseX Storage could not read the site version", http.StatusBadGateway)
		}
		return
	}

	key := siteObjectKey(site, version, clean)
	info, err := s.client.StatObject(r.Context(), s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		if isGarageMissing(err) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "CheeseX Storage could not read the object metadata", http.StatusBadGateway)
		}
		return
	}
	if info.Size > s.maxFileBytes {
		http.Error(w, "stored asset exceeds the configured serving limit", http.StatusRequestEntityTooLarge)
		return
	}
	if r.Method == http.MethodHead {
		setObjectHeaders(w, info.ContentType, info.ETag, info.LastModified)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size))
		w.WriteHeader(http.StatusOK)
		return
	}

	object, err := s.client.GetObject(r.Context(), s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		http.Error(w, "CheeseX Storage could not retrieve the object", http.StatusBadGateway)
		return
	}
	defer object.Close()
	data, err := io.ReadAll(io.LimitReader(object, s.maxFileBytes+1))
	if err != nil {
		if isGarageMissing(err) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "CheeseX Storage could not retrieve the object", http.StatusBadGateway)
		}
		return
	}
	if int64(len(data)) > s.maxFileBytes {
		http.Error(w, "stored asset exceeds the configured serving limit", http.StatusRequestEntityTooLarge)
		return
	}

	contentType := info.ContentType
	if contentType == "" {
		contentType = mime.TypeByExtension(path.Ext(clean))
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	setObjectHeaders(w, contentType, info.ETag, info.LastModified)
	http.ServeContent(w, r, path.Base(clean), info.LastModified, bytes.NewReader(data))
}

func siteObjectKey(site, version, relativePath string) string {
	return "sites/" + site + "/" + version + "/" + relativePath
}

func activeVersionKey(site string) string {
	return "sites/" + site + "/.cheesex/active-version"
}

func setObjectHeaders(w http.ResponseWriter, contentType, etag string, modified time.Time) {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if !modified.IsZero() {
		w.Header().Set("Last-Modified", modified.UTC().Format(http.TimeFormat))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=60")
}

func isGarageMissing(err error) bool {
	if err == nil {
		return false
	}
	response := minio.ToErrorResponse(err)
	return response.StatusCode == http.StatusNotFound || response.Code == "NoSuchKey" || response.Code == "NoSuchBucket"
}

var _ Backend = (*GarageStore)(nil)
