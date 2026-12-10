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
				S3AccessKey: "GKprovider", S3SecretKey: strings.Repeat("s", 40),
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
	if saved.Storage == nil || saved.Storage.S3SecretKey != strings.Repeat("s", 40) {
		t.Fatal("storage credentials were not saved")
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

func TestWriteGarageComposeEnvOnlyIncludesBootstrapSecretsWhenRequested(t *testing.T) {
	dir := t.TempDir()
	providerPath := filepath.Join(dir, "provider.json")
	member := &StorageMembership{
		PoolID: "pool-1", S3Endpoint: "https://s3.example.test",
		S3Bucket: "cheesex-shared", S3Region: "garage",
		S3AccessKey: "GKprovider", S3SecretKey: strings.Repeat("s", 40),
		RPCSecret: strings.Repeat("b", 64), RPCPublicAddress: "node-a.mesh:3901",
	}
	if err := saveCredentials(providerPath, credentials{
		ProviderID: "provider-1", Token: "provider-token",
		ControlPlane: "https://control.example.test", Storage: member,
	}); err != nil {
		t.Fatal(err)
	}

	normalPath := filepath.Join(dir, "member.env")
	if err := WriteGarageComposeEnv(providerPath, normalPath, "", "", false); err != nil {
		t.Fatal(err)
	}
	normalBytes, err := os.ReadFile(normalPath)
	if err != nil {
		t.Fatal(err)
	}
	normal := string(normalBytes)
	if strings.Contains(normal, member.S3SecretKey) || strings.Contains(normal, "GARAGE_DEFAULT_SECRET_KEY") {
		t.Fatal("regular pool member Compose env must not contain bootstrap credentials")
	}

	bootstrapPath := filepath.Join(dir, "bootstrap.env")
	if err := WriteGarageComposeEnv(providerPath, bootstrapPath, "", "", true); err != nil {
		t.Fatal(err)
	}
	bootstrapBytes, err := os.ReadFile(bootstrapPath)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := string(bootstrapBytes)
	for _, expected := range []string{
		"CHEESEX_GARAGE_CONFIG=",
		"CHEESEX_GARAGE_META_DIR=",
		"CHEESEX_GARAGE_DATA_DIR=",
		"GARAGE_DEFAULT_ACCESS_KEY=" + strconv.Quote(member.S3AccessKey),
		"GARAGE_DEFAULT_SECRET_KEY=" + strconv.Quote(member.S3SecretKey),
		"GARAGE_DEFAULT_BUCKET=" + strconv.Quote(member.S3Bucket),
	} {
		if !strings.Contains(bootstrap, expected) {
			t.Errorf("bootstrap env missing %q", expected)
		}
	}
	if runtime.GOOS != "windows" {
		for _, path := range []string{normalPath, bootstrapPath} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0600 {
				t.Errorf("%s permissions = %o, want 600", path, info.Mode().Perm())
			}
		}
	}
}
