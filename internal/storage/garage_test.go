package storage

import (
	"errors"
	"testing"
)

func TestParseGarageEndpoint(t *testing.T) {
	tests := []struct {
		name string
		raw string
		wantHost string
		wantSecure bool
		wantErr bool
	}{
		{name: "local Garage", raw: "http://127.0.0.1:3900", wantHost: "127.0.0.1:3900"},
		{name: "localhost Garage", raw: "http://localhost:3900", wantHost: "localhost:3900"},
		{name: "TLS Garage", raw: "https://s3.example.test", wantHost: "s3.example.test", wantSecure: true},
		{name: "remote HTTP rejected", raw: "http://s3.example.test", wantErr: true},
		{name: "endpoint with path rejected", raw: "https://s3.example.test/storage", wantErr: true},
		{name: "credentials rejected", raw: "https://user:pass@s3.example.test", wantErr: true},
		{name: "missing scheme rejected", raw: "s3.example.test:3900", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			host, secure, err := parseGarageEndpoint(tc.raw)
			if tc.wantErr {
				if err == nil { t.Fatal("expected endpoint validation error") }
				return
			}
			if err != nil { t.Fatal(err) }
			if host != tc.wantHost { t.Fatalf("host = %q, want %q", host, tc.wantHost) }
			if secure != tc.wantSecure { t.Fatalf("secure = %v, want %v", secure, tc.wantSecure) }
		})
	}
}

func TestGarageConfigFromEnvRequiresCredentialsAndBucket(t *testing.T) {
	t.Setenv("CHEESEX_GARAGE_ENDPOINT", "")
	t.Setenv("CHEESEX_GARAGE_ACCESS_KEY", "")
	t.Setenv("CHEESEX_GARAGE_SECRET_KEY", "")
	t.Setenv("CHEESEX_GARAGE_BUCKET", "")
	t.Setenv("CHEESEX_GARAGE_REGION", "")
	t.Setenv("CHEESEX_STORAGE_MAX_FILE_BYTES", "")

	_, err := GarageConfigFromEnv()
	if !errors.Is(err, ErrGarageNotConfigured) {
		t.Fatalf("expected ErrGarageNotConfigured, got %v", err)
	}
}

func TestGarageConfigFromEnvReadsS3Settings(t *testing.T) {
	t.Setenv("CHEESEX_GARAGE_ENDPOINT", "http://garage:3900")
	t.Setenv("CHEESEX_GARAGE_ACCESS_KEY", "cheesex-access")
	t.Setenv("CHEESEX_GARAGE_SECRET_KEY", "cheesex-secret")
	t.Setenv("CHEESEX_GARAGE_BUCKET", "cheesex-storage")
	t.Setenv("CHEESEX_GARAGE_REGION", "garage")
	t.Setenv("CHEESEX_STORAGE_MAX_FILE_BYTES", "5242880")

	cfg, err := GarageConfigFromEnv()
	if err != nil { t.Fatal(err) }
	if cfg.Endpoint != "http://garage:3900" || cfg.AccessKey != "cheesex-access" || cfg.SecretKey != "cheesex-secret" {
		t.Fatalf("unexpected Garage credentials config: %+v", cfg)
	}
	if cfg.Bucket != "cheesex-storage" || cfg.Region != "garage" || cfg.MaxFileBytes != 5<<20 {
		t.Fatalf("unexpected Garage bucket/config values: %+v", cfg)
	}
}

func TestGarageBucketAndObjectKeys(t *testing.T) {
	for _, bucket := range []string{"cheesex-storage", "assets-01", "site.files"} {
		if !validBucketName(bucket) { t.Errorf("expected bucket name %q to be accepted", bucket) }
	}
	for _, bucket := range []string{"CheeseX", "ab", "bad..bucket", "-invalid", "invalid-"} {
		if validBucketName(bucket) { t.Errorf("expected bucket name %q to be rejected", bucket) }
	}
	if got, want := siteObjectKey("my-site", "v2", "assets/app.css"), "sites/my-site/v2/assets/app.css"; got != want {
		t.Fatalf("site key = %q, want %q", got, want)
	}
	if got, want := activeVersionKey("my-site"), "sites/my-site/.cheesex/active-version"; got != want {
		t.Fatalf("active marker key = %q, want %q", got, want)
	}
}
