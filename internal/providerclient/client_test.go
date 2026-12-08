package providerclient

import "testing"

func TestNormalizeControlPlane(t *testing.T) {
	got, err := normalizeControlPlane("")
	if err != nil { t.Fatal(err) }
	if got != defaultControlPlane { t.Fatalf("got %q, want %q", got, defaultControlPlane) }

	got, err = normalizeControlPlane("https://example.com/")
	if err != nil { t.Fatal(err) }
	if got != "https://example.com" { t.Fatalf("unexpected normalized URL: %q", got) }
}

func TestNormalizeControlPlaneRejectsInsecureRemoteHTTP(t *testing.T) {
	if _, err := normalizeControlPlane("http://example.com"); err == nil {
		t.Fatal("expected remote HTTP URL to be rejected")
	}
}

func TestNormalizeControlPlaneAllowsLoopbackHTTP(t *testing.T) {
	for _, value := range []string{"http://localhost:8787", "http://127.0.0.1:8787", "http://[::1]:8787"} {
		if _, err := normalizeControlPlane(value); err != nil { t.Errorf("%s: %v", value, err) }
	}
}
