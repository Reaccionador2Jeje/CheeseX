package providerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/host"
)

const defaultControlPlane = "https://cheesex-control-plane.cristopheriguaran-7.workers.dev"

type Options struct {
	DockerInventory string
	ControlPlane    string
	Name            string
	EnrollmentToken string
	Interval        time.Duration
	ConfigPath      string
}

type credentials struct {
	ProviderID string `json:"provider_id"`
	Token      string `json:"provider_token"`
	Name       string `json:"name"`
	ControlPlane string `json:"control_plane"`
	Storage *StorageMembership `json:"storage,omitempty"`
}

type capacityPayload struct {
	CPUTotal int `json:"cpu_total"`
	CPUAvailable int `json:"cpu_available"`
	MemoryTotalMB uint64 `json:"memory_total_mb"`
	MemoryAvailableMB uint64 `json:"memory_available_mb"`
	Platform string `json:"platform"`
}

type enrollmentResponse struct {
	Provider struct {
		ID string `json:"id"`
	} `json:"provider"`
	ProviderToken string `json:"provider_token"`
}

func Run(ctx context.Context, opts Options, logf func(string, ...any)) error {
	if logf == nil { logf = func(string, ...any) {} }
	if opts.Interval <= 0 { opts.Interval = 30 * time.Second }
	base, err := normalizeControlPlane(opts.ControlPlane)
	if err != nil { return err }
	path := opts.ConfigPath
	if path == "" {
		dir, e := os.UserConfigDir()
		if e != nil { return e }
		path = filepath.Join(dir, "CheeseX", "provider.json")
	}
	client := &http.Client{Timeout: 12 * time.Second}
	creds, err := loadCredentials(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) { return fmt.Errorf("read provider config: %w", err) }
	if creds.ProviderID != "" {
		if creds.ControlPlane != base { return errors.New("saved provider belongs to a different control plane; use a separate --config file") }
	} else {
		if strings.TrimSpace(opts.Name) == "" { return errors.New("provider name is required for first enrollment (--name)") }
		if strings.TrimSpace(opts.EnrollmentToken) == "" { return errors.New("first enrollment requires --enrollment-token") }
		payload, e := collectPayload()
		if e != nil { return e }
		var enrolled enrollmentResponse
		if e = requestJSON(ctx, client, http.MethodPost, base+"/v1/providers/enroll", opts.EnrollmentToken, payloadWithName(opts.Name, payload), &enrolled); e != nil {
			return fmt.Errorf("provider enrollment failed: %w", e)
		}
		if enrolled.Provider.ID == "" || enrolled.ProviderToken == "" { return errors.New("control plane returned incomplete provider credentials") }
		creds = credentials{ProviderID: enrolled.Provider.ID, Token: enrolled.ProviderToken, Name: opts.Name, ControlPlane: base}
		if e = saveCredentials(path, creds); e != nil { return fmt.Errorf("save provider credentials: %w", e) }
		logf("Enrolled provider %q (%s); credentials saved to %s", creds.Name, creds.ProviderID, path)
	}
	if opts.DockerInventory != "" {
		if runtime.GOOS != "linux" { return errors.New("Docker provider requires Linux") }
		data, e := json.Marshal(credentials{ProviderID: creds.ProviderID, Token: creds.Token, ControlPlane: base})
		if e != nil { return e }
		child := exec.CommandContext(ctx, "node", "deploy/docker/provider.mjs", opts.DockerInventory, "--connect")
		child.Stdin = bytes.NewReader(data)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		child.Env = append(os.Environ(), "CHEESEX_ENROLLMENT_TOKEN=", "NODE_OPTIONS=")
		if e := child.Start(); e != nil { return e }
		go func() {
			if e := child.Wait(); e != nil && ctx.Err() == nil { logf("Docker provider stopped: %v", e) }
		}()
	}
	send := func() error {
		payload, e := collectPayload()
		if e != nil { return e }
		var result map[string]any
		endpoint := fmt.Sprintf("%s/v1/providers/%s/heartbeat", base, url.PathEscape(creds.ProviderID))
		if e = requestJSON(ctx, client, http.MethodPost, endpoint, creds.Token, payload, &result); e != nil { return e }
		logf("Heartbeat OK · CPU %d/%d · memory %d/%d MB", payload.CPUAvailable, payload.CPUTotal, payload.MemoryAvailableMB, payload.MemoryTotalMB)
		if payload.Platform == "linux" {
			if jobErr := processLinuxJobs(ctx, client, base, creds, logf); jobErr != nil {
				logf("CXVI Linux job processing failed: %v", jobErr)
			}
		}
		if creds.Storage != nil && creds.Storage.Registered {
			if storageErr := storageHeartbeat(ctx, client, creds); storageErr != nil {
				logf("Storage heartbeat failed: %v", storageErr)
			}
		}
		return nil
	}
	if err := send(); err != nil { return fmt.Errorf("initial provider heartbeat: %w", err) }
	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done(): return nil
		case <-ticker.C:
			if err := send(); err != nil { logf("Heartbeat failed: %v", err) }
		}
	}
}

func normalizeControlPlane(raw string) (string, error) {
	if raw == "" { raw = defaultControlPlane }
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(u.Hostname()))) {
		return "", errors.New("control plane must use HTTPS (HTTP is allowed only for localhost)")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

func isLoopbackHost(hostname string) bool {
	if hostname == "localhost" { return true }
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}

func collectPayload() (capacityPayload, error) {
	c, err := host.Collect()
	if err != nil { return capacityPayload{}, err }
	total := c.MemoryTotal / (1024 * 1024)
	available := c.MemoryFree / (1024 * 1024)
	if total == 0 || available == 0 { return capacityPayload{}, errors.New("host reported insufficient memory capacity") }
	if available > total { available = total }
	platform := runtime.GOOS
	return capacityPayload{CPUTotal:c.CPUs, CPUAvailable:c.CPUs, MemoryTotalMB:total, MemoryAvailableMB:available, Platform:platform}, nil
}

func payloadWithName(name string, p capacityPayload) map[string]any {
	return map[string]any{"name":strings.TrimSpace(name), "cpu_total":p.CPUTotal, "cpu_available":p.CPUAvailable, "memory_total_mb":p.MemoryTotalMB, "memory_available_mb":p.MemoryAvailableMB, "platform":p.Platform}
}

func requestJSON(ctx context.Context, client *http.Client, method, endpoint, token string, payload any, target any) error {
	body, err := json.Marshal(payload)
	if err != nil { return err }
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil { return err }
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct { Error string `json:"error"` }
		_ = json.NewDecoder(resp.Body).Decode(&apiErr)
		if apiErr.Error == "" { apiErr.Error = resp.Status }
		return fmt.Errorf("control plane returned %s: %s", resp.Status, apiErr.Error)
	}
	if target != nil {
		if err := json.NewDecoder(resp.Body).Decode(target); err != nil { return fmt.Errorf("decode control-plane response: %w", err) }
	}
	return nil
}

func loadCredentials(path string) (credentials, error) {
	var c credentials
	data, err := os.ReadFile(path)
	if err != nil { return c, err }
	err = json.Unmarshal(data, &c)
	if err == nil && (c.ProviderID == "" || c.Token == "" || c.ControlPlane == "") { err = errors.New("provider config is incomplete") }
	return c, err
}

func saveCredentials(path string, c credentials) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { return err }
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil { return err }
	tmp, err := os.CreateTemp(filepath.Dir(path), ".provider-*.tmp")
	if err != nil { return err }
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err != nil { tmp.Close(); return err }
	if _, err = tmp.Write(data); err != nil { tmp.Close(); return err }
	if err = tmp.Sync(); err != nil { tmp.Close(); return err }
	if err = tmp.Close(); err != nil { return err }
	return os.Rename(name, path)
}
