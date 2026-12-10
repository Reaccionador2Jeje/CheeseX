package providerclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestJoinStorageSavesPrivateMembership(t *testing.T) {
	var received bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/providers/provider-123/storage/invitations/accept" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer provider-token" {
			t.Fatal("provider bearer token was not sent")
		}
		var body struct {
			Invitation string `json:"invitation_code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Invitation != strings.Repeat("a", 64) {
			t.Fatalf("unexpected invitation code: %q", body.Invitation)
		}
		received = true
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"storage_cluster": StorageMembership{
				PoolID: "pool-123", PoolName: "trusted-storage",
				ReplicationFactor: 3, S3Endpoint: "https://s3.example.test",
				S3Bucket: "cheesex-shared", S3Region: "garage",
				RPCSecret: strings.Repeat("a", 64), RPCPublicAddress: "node-a.mesh:3901",
				Zone: "zone-a", CapacityBytes: 100000000000,
				BootstrapPeers: []string{},
			},
		})
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "provider.json")
	if err := saveCredentials(path, credentials{
		ProviderID: "provider-123", Token: "provider-token", Name: "provider-a", ControlPlane: server.URL,
	}); err != nil {
		t.Fatal(err)
	}
	member, err := JoinStorage(context.Background(), path, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if !received {
		t.Fatal("expected invitation request to be sent")
	}
	if member.PoolID != "pool-123" || member.ReplicationFactor != 3 || member.Registered {
		t.Fatalf("unexpected saved member state: %+v", member)
	}
	saved, err := loadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Storage == nil || saved.Storage.S3SecretKey != "" || saved.Storage.RPCSecret != strings.Repeat("a", 64) {
		t.Fatal("Storage membership without S3 credentials was not saved")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("provider config permissions = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestWriteGarageConfigCreatesPrivateTOML(t *testing.T) {
	dir := t.TempDir()
	providerPath := filepath.Join(dir, "provider.json")
	configPath := filepath.Join(dir, "garage", "garage.toml")
	member := &StorageMembership{
		PoolID: "pool-1", PoolName: "replicated",
		ReplicationFactor: 3, S3Endpoint: "https://s3.example.test",
		S3Bucket: "cheesex-shared", S3Region: "garage",
		S3AccessKey: "GKprovider", S3SecretKey: strings.Repeat("s", 40),
		RPCSecret: strings.Repeat("b", 64), RPCPublicAddress: "node-a.mesh:3901",
		Zone: "zone-a", CapacityBytes: 100000000000,
		BootstrapPeers: []string{
			strings.Repeat("c", 64) + "@node-b.mesh:3901",
		},
	}
	if err := saveCredentials(providerPath, credentials{
		ProviderID: "provider-1", Token: "provider-token",
		ControlPlane: "https://control.example.test", Storage: member,
	}); err != nil {
		t.Fatal(err)
	}

	if err := WriteGarageConfig(providerPath, configPath, "/garage/meta", "/garage/data"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, expected := range []string{
		"replication_factor = 3",
		"rpc_secret = " + strconv.Quote(strings.Repeat("b", 64)),
		"rpc_public_addr = \"node-a.mesh:3901\"",
		"bootstrap_peers = [",
		"metadata_dir = \"/garage/meta\"",
		"data_dir = \"/garage/data\"",
		"api_bind_addr = \"127.0.0.1:3900\"",
		"public_endpoint = \"https://s3.example.test\"",
	} {
		if !strings.Contains(content, expected) {
			t.Errorf("Garage config does not contain %q", expected)
		}
	}
	if strings.Contains(content, member.S3SecretKey) {
		t.Fatal("Garage TOML must not contain the provider's S3 secret")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(configPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("Garage TOML permissions = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestDefaultGarageConfigPath(t *testing.T) {
	customProviderPath := filepath.Join(t.TempDir(), "provider.json")
	got, err := DefaultGarageConfigPath(customProviderPath)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(customProviderPath), "garage", "garage.toml")
	if got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestApplyStorageEnvironmentUsesSavedMembership(t *testing.T) {
	for _, key := range []string{
		"CHEESEX_GARAGE_ENDPOINT", "CHEESEX_GARAGE_ACCESS_KEY",
		"CHEESEX_GARAGE_SECRET_KEY", "CHEESEX_GARAGE_BUCKET", "CHEESEX_GARAGE_REGION",
	} {
		t.Setenv(key, "")
	}
	path := filepath.Join(t.TempDir(), "provider.json")
	if err := saveCredentials(path, credentials{
		ProviderID: "provider-1", Token: "provider-token", ControlPlane: "https://control.example.test",
		Storage: &StorageMembership{
			S3Endpoint: "https://s3.example.test", S3AccessKey: "GKprovider",
			S3SecretKey: "secret-s3-key", S3Bucket: "cheesex-shared", S3Region: "garage",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ApplyStorageEnvironment(path); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{
		"CHEESEX_GARAGE_ENDPOINT": "https://s3.example.test",
		"CHEESEX_GARAGE_ACCESS_KEY": "GKprovider",
		"CHEESEX_GARAGE_SECRET_KEY": "secret-s3-key",
		"CHEESEX_GARAGE_BUCKET": "cheesex-shared",
		"CHEESEX_GARAGE_REGION": "garage",
	}
	for key, want := range values {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestRegisterStorageNodeAndHeartbeat(t *testing.T) {
	var registeredID string
	var heartbeatCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/providers/provider-1/storage/register":
			if r.Header.Get("Authorization") != "Bearer provider-token" {
				t.Error("register request missing provider token")
			}
			var input struct {
				NodeID string `json:"garage_node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			registeredID = input.NodeID
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(storageRegisterResponse{
				ProviderID: "provider-1", GarageNodeID: input.NodeID, Status: "pending_layout",
			})
		case "/v1/providers/provider-1/storage/heartbeat":
			heartbeatCount++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
		default:
			t.Errorf("unexpected storage endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "provider.json")
	member := &StorageMembership{
		PoolID: "pool-1", RPCSecret: strings.Repeat("d", 64),
		RPCPublicAddress: "node-a.mesh:3901",
	}
	creds := credentials{
		ProviderID: "provider-1", Token: "provider-token",
		ControlPlane: server.URL, Storage: member,
	}
	if err := saveCredentials(path, creds); err != nil {
		t.Fatal(err)
	}

	nodeID := strings.Repeat("e", 64)
	registered, err := RegisterStorageNode(context.Background(), path, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if registered.GarageNodeID != nodeID || !registered.Registered || registeredID != nodeID {
		t.Fatalf("storage node was not registered: %+v", registered)
	}
	loaded, err := loadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Storage == nil || !loaded.Storage.Registered {
		t.Fatal("registered state was not persisted")
	}
	if err := storageHeartbeat(context.Background(), &http.Client{}, loaded); err != nil {
		t.Fatal(err)
	}
	if heartbeatCount != 1 {
		t.Fatalf("storage heartbeats = %d, want 1", heartbeatCount)
	}
}

func TestWriteGarageComposeEnvContainsOnlyPersistentNodePaths(t *testing.T) {
	dir := t.TempDir()
	providerPath := filepath.Join(dir, "provider.json")
	member := &StorageMembership{
		PoolID: "pool-1", RPCSecret: strings.Repeat("b", 64),
		RPCPublicAddress: "node-a.mesh:3901",
	}
	if err := saveCredentials(providerPath, credentials{
		ProviderID: "provider-1", Token: "provider-token",
		ControlPlane: "https://control.example.test", Storage: member,
	}); err != nil {
		t.Fatal(err)
	}

	output := filepath.Join(dir, "compose.env")
	if err := WriteGarageComposeEnv(providerPath, output, "", ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, required := range []string{"CHEESEX_GARAGE_CONFIG=", "CHEESEX_GARAGE_META_DIR=", "CHEESEX_GARAGE_DATA_DIR="} {
		if !strings.Contains(content, required) {
			t.Errorf("Compose env is missing %s", required)
		}
	}
	for _, forbidden := range []string{"GARAGE_DEFAULT_ACCESS_KEY", "GARAGE_DEFAULT_SECRET_KEY", "GARAGE_DEFAULT_BUCKET"} {
		if strings.Contains(content, forbidden) {
			t.Errorf("Compose env must not contain bootstrap setting %s", forbidden)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(output)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("Compose env permissions = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestSyncStorageCredentialsAfterLayoutActivation(t *testing.T) {
	var syncCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/providers/provider-sync/storage/credentials/sync" {
			t.Fatalf("unexpected storage sync path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer provider-token" {
			t.Fatal("provider sync request missing bearer token")
		}
		syncCount++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"storage": map[string]string{
				"s3_endpoint": "https://s3.example.test",
				"s3_bucket": "cheesex-shared",
				"s3_region": "garage",
				"s3_access_key": "GKprovider",
				"s3_secret_key": strings.Repeat("s", 40),
			},
		})
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "provider.json")
	member := &StorageMembership{
		PoolID: "pool-1", RPCSecret: strings.Repeat("b", 64),
		RPCPublicAddress: "node-a.mesh:3901", Registered: true,
	}
	if err := saveCredentials(path, credentials{
		ProviderID: "provider-sync", Token: "provider-token",
		ControlPlane: server.URL, Storage: member,
	}); err != nil {
		t.Fatal(err)
	}

	synced, err := SyncStorageCredentials(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if syncCount != 1 {
		t.Fatalf("sync calls = %d, want 1", syncCount)
	}
	if synced.S3AccessKey != "GKprovider" || synced.S3SecretKey != strings.Repeat("s", 40) ||
		synced.S3Bucket != "cheesex-shared" || synced.S3Region != "garage" {
		t.Fatalf("unexpected synchronized credentials: %+v", synced)
	}
	saved, err := loadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Storage == nil || saved.Storage.S3SecretKey != strings.Repeat("s", 40) {
		t.Fatal("synchronized per-provider S3 secret was not persisted")
	}
}
