package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	response := httptest.NewRecorder()
	New().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusOK { t.Fatalf("expected 200, got %d", response.Code) }
}

func TestServiceCatalog(t *testing.T) {
	response := httptest.NewRecorder()
	New().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/platform/services", nil))
	if response.Code != http.StatusOK { t.Fatalf("expected 200, got %d", response.Code) }
}
