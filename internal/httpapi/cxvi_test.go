package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCXVITowersRequireToken(t *testing.T) {
	response:=httptest.NewRecorder()
	testHandler(t,"").ServeHTTP(response,httptest.NewRequest(http.MethodGet,"/v1/towers",nil))
	if response.Code!=http.StatusServiceUnavailable { t.Fatalf("expected CXVI disabled response 503, got %d: %s",response.Code,response.Body.String()) }
}

func TestCXVITowersRejectInvalidToken(t *testing.T) {
	t.Setenv("CHEESEX_CXVI_TOKEN","cxvi-test-token")
	response:=httptest.NewRecorder()
	testHandler(t,"").ServeHTTP(response,httptest.NewRequest(http.MethodGet,"/v1/towers",nil))
	if response.Code!=http.StatusUnauthorized { t.Fatalf("expected 401, got %d: %s",response.Code,response.Body.String()) }
}
