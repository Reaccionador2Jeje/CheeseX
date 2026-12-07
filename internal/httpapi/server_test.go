package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	response := httptest.NewRecorder()
	New().ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("expected status 200, got %d", response.Code) }
}
