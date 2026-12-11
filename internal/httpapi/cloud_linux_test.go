package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/towers"
)

func TestCloudLinuxClientStartUsesCloudControlPlane(t *testing.T) {
	var gotAuth, gotPath string
	var gotPayload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tower_id":"123e4567-e89b-12d3-a456-426614174000","runtime":{"status":"running"}}`))
	}))
	defer server.Close()
	t.Setenv("CHEESEX_CXVI_CLOUD_URL", server.URL)
	client := newCloudLinuxClient("test-token")
	_, err := client.start(context.Background(), towers.Tower{
		ID: "123e4567-e89b-12d3-a456-426614174000",
		LinuxDistro: "debian",
		Capacity: towers.Resources{CPUMilli: 250, MemoryMiB: 1024},
	})
	if err != nil { t.Fatalf("start request failed: %v", err) }
	if gotAuth != "Bearer test-token" { t.Fatalf("unexpected authorization header: %q", gotAuth) }
	if gotPath != "/v1/cxvi/linux/cloud-towers" { t.Fatalf("unexpected path: %q", gotPath) }
	if gotPayload["distro"] != "debian" || gotPayload["tower_id"] != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("unexpected request payload: %#v", gotPayload)
	}
	if gotPayload["cpu_milli"] != float64(250) || gotPayload["memory_mib"] != float64(1024) {
		t.Fatalf("unexpected resource payload: %#v", gotPayload)
	}
}

func TestCloudLinuxClientReturnsControlPlaneErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"no capacity"}`, http.StatusConflict)
	}))
	defer server.Close()
	t.Setenv("CHEESEX_CXVI_CLOUD_URL", server.URL)
	client := newCloudLinuxClient("test-token")
	_, err := client.status(context.Background(), "123e4567-e89b-12d3-a456-426614174000")
	if err == nil { t.Fatal("expected Control Plane error") }
}

func TestCloudRuntimeRunning(t *testing.T) {
	if !cloudRuntimeRunning(map[string]any{"runtime": map[string]any{"running": true}}) {
		t.Fatal("expected running runtime to be detected")
	}
	if cloudRuntimeRunning(map[string]any{"runtime": map[string]any{"running": false}}) {
		t.Fatal("stopped runtime must not be detected as running")
	}
}
