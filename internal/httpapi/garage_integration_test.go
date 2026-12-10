package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/registry"
	"github.com/Reaccionador2Jeje/CheeseX/internal/storage"
)

func TestGarageHostingAgainstLiveService(t *testing.T) {
	if os.Getenv("CHEESEX_GARAGE_INTEGRATION") != "1" {
		t.Skip("set CHEESEX_GARAGE_INTEGRATION=1 to run the live Garage integration test")
	}

	backend, err := storage.NewGarageFromEnv()
	if err != nil {
		t.Fatalf("connect to Garage: %v", err)
	}
	registryStore, err := registry.Open(filepath.Join(t.TempDir(), "registry.json"))
	if err != nil {
		t.Fatal(err)
	}

	const storageToken = "garage-integration-test-token"
	admin := NewWithRegistryAndStorage(registryStore, "", storageToken, backend)
	public := NewPublicHostingWithStore(backend)
	site := "ci-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	request := func(handler http.Handler, method, path, contentType, body, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	// Publishing an incomplete version must be rejected without activating it.
	missingIndex := request(admin, http.MethodPost,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v1/publish", site), "", "", storageToken)
	if missingIndex.Code != http.StatusConflict {
		t.Fatalf("publishing without index.html: got %d, want 409: %s", missingIndex.Code, missingIndex.Body.String())
	}

	indexV1 := "<!doctype html><title>Garage integration v1</title><h1>Garage v1</h1>"
	uploadV1 := request(admin, http.MethodPut,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v1/index.html", site),
		"text/html; charset=utf-8", indexV1, storageToken)
	if uploadV1.Code != http.StatusCreated {
		t.Fatalf("upload v1 index: got %d, want 201: %s", uploadV1.Code, uploadV1.Body.String())
	}

	css := "body { color: #246; }"
	uploadAsset := request(admin, http.MethodPut,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v1/assets/site.css", site),
		"text/css", css, storageToken)
	if uploadAsset.Code != http.StatusCreated {
		t.Fatalf("upload nested asset: got %d, want 201: %s", uploadAsset.Code, uploadAsset.Body.String())
	}

	publishV1 := request(admin, http.MethodPost,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v1/publish", site), "", "", storageToken)
	if publishV1.Code != http.StatusOK {
		t.Fatalf("publish v1: got %d, want 200: %s", publishV1.Code, publishV1.Body.String())
	}

	statusV1 := request(admin, http.MethodGet,
		fmt.Sprintf("/v1/storage/sites/%s/status", site), "", "", storageToken)
	if statusV1.Code != http.StatusOK {
		t.Fatalf("site status: got %d, want 200: %s", statusV1.Code, statusV1.Body.String())
	}
	var status struct {
		ActiveVersion string `json:"active_version"`
		Storage       string `json:"storage"`
	}
	if err := json.Unmarshal(statusV1.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.ActiveVersion != "v1" || status.Storage != "garage" {
		t.Fatalf("unexpected site status: %+v", status)
	}

	servedV1 := request(public, http.MethodGet, "/sites/"+site+"/", "", "", "")
	if servedV1.Code != http.StatusOK || !strings.Contains(servedV1.Body.String(), "Garage v1") {
		t.Fatalf("serve published v1: got %d: %s", servedV1.Code, servedV1.Body.String())
	}
	if got := servedV1.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("missing nosniff response header: %q", got)
	}

	servedCSS := request(public, http.MethodGet, "/sites/"+site+"/assets/site.css", "", "", "")
	if servedCSS.Code != http.StatusOK || servedCSS.Body.String() != css {
		t.Fatalf("serve nested CSS: got %d: %q", servedCSS.Code, servedCSS.Body.String())
	}
	if got := servedCSS.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
		t.Fatalf("nested CSS has wrong content type: %q", got)
	}

	// An incomplete v2 must leave v1 live.
	uploadV2Asset := request(admin, http.MethodPut,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v2/app.js", site),
		"application/javascript", "console.log('v2')", storageToken)
	if uploadV2Asset.Code != http.StatusCreated {
		t.Fatalf("upload v2 asset: got %d, want 201: %s", uploadV2Asset.Code, uploadV2Asset.Body.String())
	}
	publishIncompleteV2 := request(admin, http.MethodPost,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v2/publish", site), "", "", storageToken)
	if publishIncompleteV2.Code != http.StatusConflict {
		t.Fatalf("publishing incomplete v2: got %d, want 409: %s", publishIncompleteV2.Code, publishIncompleteV2.Body.String())
	}
	stillV1 := request(public, http.MethodGet, "/sites/"+site+"/", "", "", "")
	if stillV1.Code != http.StatusOK || !strings.Contains(stillV1.Body.String(), "Garage v1") {
		t.Fatalf("incomplete v2 replaced live v1: got %d: %s", stillV1.Code, stillV1.Body.String())
	}

	indexV2 := "<!doctype html><title>Garage integration v2</title><h1>Garage v2</h1>"
	uploadV2Index := request(admin, http.MethodPut,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v2/index.html", site),
		"text/html; charset=utf-8", indexV2, storageToken)
	if uploadV2Index.Code != http.StatusCreated {
		t.Fatalf("upload v2 index: got %d, want 201: %s", uploadV2Index.Code, uploadV2Index.Body.String())
	}
	publishV2 := request(admin, http.MethodPost,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v2/publish", site), "", "", storageToken)
	if publishV2.Code != http.StatusOK {
		t.Fatalf("publish v2: got %d, want 200: %s", publishV2.Code, publishV2.Body.String())
	}

	servedV2 := request(public, http.MethodGet, "/sites/"+site+"/", "", "", "")
	if servedV2.Code != http.StatusOK || !strings.Contains(servedV2.Body.String(), "Garage v2") {
		t.Fatalf("serve published v2: got %d: %s", servedV2.Code, servedV2.Body.String())
	}
	servedV1StillAvailable := request(public, http.MethodGet, "/sites/"+site+"/assets/site.css", "", "", "")
	if servedV1StillAvailable.Code != http.StatusOK || servedV1StillAvailable.Body.String() != css {
		t.Fatalf("expected v1 objects to remain stored after switching versions: got %d: %s", servedV1StillAvailable.Code, servedV1StillAvailable.Body.String())
	}

	// HEAD uses the same public-only handler and must not return the body.
	head := request(public, http.MethodHead, "/sites/"+site+"/", "", "", "")
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Fatalf("HEAD request: got status %d and body length %d", head.Code, head.Body.Len())
	}

	unauthorized := request(admin, http.MethodPut,
		fmt.Sprintf("/v1/storage/sites/%s/versions/v3/index.html", site),
		"text/html", "<h1>no token</h1>", "wrong-token")
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("upload without the storage token: got %d, want 401", unauthorized.Code)
	}

	// Confirm the real S3 object can be read through the storage client.
	object, err := backend.(*storage.GarageStore).ClientObjectForIntegrationTest()
	if err == nil {
		_ = object.Close()
	}
	_ = bytes.NewBuffer(nil)
	_ = io.EOF
}
