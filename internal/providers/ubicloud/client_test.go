package ubicloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewRequiresCredentials(t *testing.T) {
	_, err := New(Config{})
	if !errors.Is(err, ErrMissingConfig) { t.Fatalf("expected missing config error, got %v", err) }
}

func TestListVMsUsesBearerAndUbicloudPath(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"count":1,"items":[{"id":"vm123","name":"cxvi-test","location":"eu-central-h1","state":"running","size":"burstable-1","boot_image":"debian"}]}`))
	}))
	defer server.Close()
	client, err := New(Config{BaseURL:server.URL, ProjectID:"project-1", Location:"eu-central-h1", Token:"test-token"})
	if err != nil { t.Fatal(err) }
	result, err := client.ListVMs(context.Background())
	if err != nil { t.Fatal(err) }
	if gotPath != "/project/project-1/location/eu-central-h1/vm" { t.Fatalf("unexpected path: %s", gotPath) }
	if gotAuth != "Bearer test-token" { t.Fatalf("unexpected auth header: %s", gotAuth) }
	if result.Count != 1 || len(result.Items) != 1 || result.Items[0].Name != "cxvi-test" { t.Fatalf("unexpected VM list: %#v", result) }
}

func TestCreateVMBlockedByDefault(t *testing.T) {
	client, err := New(Config{BaseURL:"https://api.ubicloud.com", ProjectID:"p", Location:"eu-central-h1", Token:"token"})
	if err != nil { t.Fatal(err) }
	_, err = client.CreateVM(context.Background(), "cxvi-test", CreateVMRequest{PublicKey:"ssh-ed25519 AAAA"})
	if !errors.Is(err, ErrProvisioningDisabled) { t.Fatalf("expected provisioning guard, got %v", err) }
}

func TestCreateVMRequiresPublicKeyWhenExplicitlyEnabled(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer server.Close()
	client, err := New(Config{BaseURL:server.URL, ProjectID:"p", Location:"eu-central-h1", Token:"token", AllowProvisioning:true})
	if err != nil { t.Fatal(err) }
	_, err = client.CreateVM(context.Background(), "cxvi-test", CreateVMRequest{})
	if err == nil { t.Fatal("expected public key validation error") }
	if called { t.Fatal("API must not be called when request validation fails") }
}

func TestStopVMUsesExpectedEndpoint(t *testing.T) {
	var method, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewEncoder(w).Encode(VM{ID:"vm123", Name:"cxvi-test", State:"stopped"})
	}))
	defer server.Close()
	client, err := New(Config{BaseURL:server.URL, ProjectID:"p", Location:"eu-central-h1", Token:"token"})
	if err != nil { t.Fatal(err) }
	_, err = client.StopVM(context.Background(), "vm123")
	if err != nil { t.Fatal(err) }
	if method != http.MethodPost || path != "/project/p/location/eu-central-h1/vm/vm123/stop" { t.Fatalf("unexpected request %s %s", method, path) }
}

func TestAPIErrorIsReturned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid token"}}`))
	}))
	defer server.Close()
	client, err := New(Config{BaseURL:server.URL, ProjectID:"p", Location:"eu-central-h1", Token:"bad"})
	if err != nil { t.Fatal(err) }
	_, err = client.ListVMs(context.Background())
	if err == nil { t.Fatal("expected API error") }
}
