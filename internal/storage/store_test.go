package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "sites"), 32)
	if err != nil { t.Fatal(err) }
	return store
}

func TestPutPublishAndServe(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Put(context.Background(), "demo", "v1", "index.html", "text/html", strings.NewReader("<h1>CheeseX</h1>")); err != nil { t.Fatal(err) }
	if err := store.Publish(context.Background(), "demo", "v1"); err != nil { t.Fatal(err) }

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/sites/demo/", nil)
	store.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("expected 200, got %d: %s", response.Code, response.Body.String()) }
	if got := response.Body.String(); got != "<h1>CheeseX</h1>" { t.Fatalf("unexpected body %q", got) }
	if got := response.Header().Get("X-Content-Type-Options"); got != "nosniff" { t.Fatalf("missing nosniff header: %q", got) }
}

func TestPublishRequiresIndex(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Put(context.Background(), "demo", "v1", "app.js", "application/javascript", strings.NewReader("console.log(1)")); err != nil { t.Fatal(err) }
	if err := store.Publish(context.Background(), "demo", "v1"); err != ErrIndexMissing { t.Fatalf("expected ErrIndexMissing, got %v", err) }
}

func TestPutRejectsTraversalAndOversize(t *testing.T) {
	store := newTestStore(t)
	for _, name := range []string{"../outside", "/absolute", "a/../../outside", "bad\\path"} {
		if _, err := store.Put(context.Background(), "demo", "v1", name, "text/plain", strings.NewReader("x")); err == nil { t.Errorf("expected invalid path for %q", name) }
	}
	if _, err := store.Put(context.Background(), "demo", "v1", "large.bin", "application/octet-stream", strings.NewReader(strings.Repeat("x", 33))); err != ErrTooLarge {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
}

func TestServeDoesNotFollowEscapingSymlink(t *testing.T) {
	store := newTestStore(t)
	siteDir := filepath.Join(store.root, "demo", "v1")
	if err := os.MkdirAll(siteDir, 0700); err != nil { t.Fatal(err) }
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(siteDir, "secret.txt")); err != nil { t.Skipf("symlinks unavailable: %v", err) }
	if _, err := store.Put(context.Background(), "demo", "v1", "index.html", "text/html", strings.NewReader("ok")); err != nil { t.Fatal(err) }
	if err := store.Publish(context.Background(), "demo", "v1"); err != nil { t.Fatal(err) }
	response := httptest.NewRecorder()
	store.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/sites/demo/secret.txt", nil))
	if response.Code != http.StatusNotFound { t.Fatalf("expected 404, got %d", response.Code) }
}

func TestStorageQuotaRejectsWritesWithoutReplacingExistingFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "quota-sites")
	store, err := OpenWithLimits(root, 32, 10)
	if err != nil { t.Fatal(err) }
	if _, err := store.Put(context.Background(), "demo", "v1", "index.html", "text/html", strings.NewReader("12345678")); err != nil { t.Fatal(err) }
	if _, err := store.Put(context.Background(), "demo", "v1", "extra.txt", "text/plain", strings.NewReader("123")); err != ErrQuotaExceeded {
		t.Fatalf("expected quota error, got %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "demo", "v1", "index.html"))
	if err != nil { t.Fatal(err) }
	if string(data) != "12345678" { t.Fatalf("existing file changed after rejected write: %q", data) }
}
