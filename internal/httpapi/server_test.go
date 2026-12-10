package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Reaccionador2Jeje/CheeseX/internal/registry"
	"github.com/Reaccionador2Jeje/CheeseX/internal/storage"
)

func testHandler(t *testing.T, enrollmentToken string) http.Handler {
	t.Helper()
	registryStore, err := registry.Open(filepath.Join(t.TempDir(), "registry.json"))
	if err != nil { t.Fatal(err) }
	localStorage, err := storage.Open(filepath.Join(t.TempDir(), "sites"), maxStaticFileBytes)
	if err != nil { t.Fatal(err) }
	return NewWithRegistryAndStorage(registryStore, enrollmentToken, "test-storage-token", localStorage)
}

func TestHealth(t *testing.T) {
	response:=httptest.NewRecorder()
	testHandler(t,"").ServeHTTP(response,httptest.NewRequest(http.MethodGet,"/health",nil))
	if response.Code!=http.StatusOK{t.Fatalf("expected 200, got %d",response.Code)}
}

func TestServiceCatalog(t *testing.T) {
	response:=httptest.NewRecorder()
	testHandler(t,"").ServeHTTP(response,httptest.NewRequest(http.MethodGet,"/v1/platform/services",nil))
	if response.Code!=http.StatusOK{t.Fatalf("expected 200, got %d",response.Code)}
}

func TestProviderEnrollmentHeartbeatAndScheduler(t *testing.T) {
	handler:=testHandler(t,"test-enrollment-secret")
	body:=[]byte(`{"name":"provider-a","cpu_total":8,"cpu_available":6,"memory_total_mb":16384,"memory_available_mb":8192}`)
	request:=httptest.NewRequest(http.MethodPost,"/v1/providers/enroll",bytes.NewReader(body))
	request.Header.Set("Authorization","Bearer test-enrollment-secret")
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	if response.Code!=http.StatusCreated{t.Fatalf("expected 201, got %d: %s",response.Code,response.Body.String())}
	var enrolled struct{Provider struct{ID string `json:"id"`} `json:"provider"`; Token string `json:"provider_token"`}
	if err:=json.Unmarshal(response.Body.Bytes(),&enrolled);err!=nil{t.Fatal(err)}
	if enrolled.Provider.ID==""||enrolled.Token==""{t.Fatal("expected provider ID and node token")}
	heartbeat:=[]byte(`{"cpu_total":8,"cpu_available":5,"memory_total_mb":16384,"memory_available_mb":4096}`)
	heartbeatReq:=httptest.NewRequest(http.MethodPost,"/v1/providers/"+enrolled.Provider.ID+"/heartbeat",bytes.NewReader(heartbeat))
	heartbeatReq.Header.Set("Authorization","Bearer "+enrolled.Token)
	heartbeatRes:=httptest.NewRecorder();handler.ServeHTTP(heartbeatRes,heartbeatReq)
	if heartbeatRes.Code!=http.StatusOK{t.Fatalf("expected heartbeat 200, got %d: %s",heartbeatRes.Code,heartbeatRes.Body.String())}
	planReq:=httptest.NewRequest(http.MethodPost,"/v1/scheduler/plan",bytes.NewReader([]byte(`{"service_id":"containers","cpu_cores":2,"memory_mb":1024}`)))
	planRes:=httptest.NewRecorder();handler.ServeHTTP(planRes,planReq)
	if planRes.Code!=http.StatusOK{t.Fatalf("expected plan 200, got %d: %s",planRes.Code,planRes.Body.String())}
}

func TestEnrollmentRequiresSecret(t *testing.T){
	handler:=testHandler(t,"required-secret")
	request:=httptest.NewRequest(http.MethodPost,"/v1/providers/enroll",bytes.NewReader([]byte(`{"name":"x","cpu_total":1,"cpu_available":1,"memory_total_mb":1,"memory_available_mb":1}`)))
	response:=httptest.NewRecorder();handler.ServeHTTP(response,request)
	if response.Code!=http.StatusUnauthorized{t.Fatalf("expected 401, got %d",response.Code)}
}

func TestProviderLocalStaticStorageAPI(t *testing.T) {
	handler := testHandler(t, "")

	upload := httptest.NewRequest(http.MethodPut, "/v1/storage/sites/demo/versions/v1/index.html", bytes.NewBufferString("<h1>Local hosting</h1>"))
	upload.Header.Set("Authorization", "Bearer test-storage-token")
	upload.Header.Set("Content-Type", "text/html")
	uploadResponse := httptest.NewRecorder()
	handler.ServeHTTP(uploadResponse, upload)
	if uploadResponse.Code != http.StatusCreated {
		t.Fatalf("expected upload 201, got %d: %s", uploadResponse.Code, uploadResponse.Body.String())
	}

	publish := httptest.NewRequest(http.MethodPost, "/v1/storage/sites/demo/versions/v1/publish", nil)
	publish.Header.Set("Authorization", "Bearer test-storage-token")
	publishResponse := httptest.NewRecorder()
	handler.ServeHTTP(publishResponse, publish)
	if publishResponse.Code != http.StatusOK {
		t.Fatalf("expected publish 200, got %d: %s", publishResponse.Code, publishResponse.Body.String())
	}

	public := httptest.NewRequest(http.MethodGet, "/sites/demo/", nil)
	publicResponse := httptest.NewRecorder()
	handler.ServeHTTP(publicResponse, public)
	if publicResponse.Code != http.StatusOK {
		t.Fatalf("expected public file 200, got %d: %s", publicResponse.Code, publicResponse.Body.String())
	}
	if got := publicResponse.Body.String(); got != "<h1>Local hosting</h1>" {
		t.Fatalf("unexpected site response %q", got)
	}
}

func TestStorageUploadRequiresToken(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodPut, "/v1/storage/sites/demo/versions/v1/index.html", bytes.NewBufferString("content"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", response.Code, response.Body.String())
	}
}

func TestPublicHostingListenerDoesNotExposeAdminAPI(t *testing.T) {
	localStorage, err := storage.Open(filepath.Join(t.TempDir(), "public-sites"), maxStaticFileBytes)
	if err != nil { t.Fatal(err) }
	handler := NewPublicHostingWithStore(localStorage)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/providers", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected public listener to hide admin API, got %d", response.Code)
	}
}
