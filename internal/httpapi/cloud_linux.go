package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/towers"
)

const defaultCXVICloudURL = "https://cheesex-control-plane.cristopheriguaran-7.workers.dev"

type cloudLinuxClient struct {
	baseURL string
	token   string
	client  *http.Client
}

func newCloudLinuxClient(token string) *cloudLinuxClient {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("CHEESEX_CXVI_CLOUD_URL")), "/")
	if baseURL == "" {
		baseURL = defaultCXVICloudURL
	}
	return &cloudLinuxClient{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: 75 * time.Second},
	}
}

func (c *cloudLinuxClient) request(ctx context.Context, method, path string, input any) (map[string]any, error) {
	if c.token == "" {
		return nil, fmt.Errorf("cloud Linux runtime requires CHEESEX_CXVI_TOKEN")
	}
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("encode cloud Linux request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("create cloud Linux request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("connect to CheeseX Cloud Control Plane: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read cloud Linux response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("cloud Linux Control Plane returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode cloud Linux response: %w", err)
	}
	return result, nil
}

func (c *cloudLinuxClient) start(ctx context.Context, tower towers.Tower) (map[string]any, error) {
	return c.request(ctx, http.MethodPost, "/v1/cxvi/linux/cloud-towers", map[string]any{
		"tower_id": tower.ID,
		"distro": tower.LinuxDistro,
		"cpu_milli": tower.Capacity.CPUMilli,
		"memory_mib": tower.Capacity.MemoryMiB,
	})
}

func (c *cloudLinuxClient) status(ctx context.Context, towerID string) (map[string]any, error) {
	return c.request(ctx, http.MethodGet, "/v1/cxvi/linux/cloud-towers/"+towerID, nil)
}

func (c *cloudLinuxClient) stop(ctx context.Context, towerID string) (map[string]any, error) {
	return c.request(ctx, http.MethodPost, "/v1/cxvi/linux/cloud-towers/"+towerID+"/stop", map[string]any{})
}

func (c *cloudLinuxClient) runCommand(ctx context.Context, towerID string, command []string) (map[string]any, error) {
	return c.request(ctx, http.MethodPost, "/v1/cxvi/linux/cloud-towers/"+towerID+"/exec", map[string]any{"command": command})
}

func cloudRuntimeRunning(payload map[string]any) bool {
	runtime, ok := payload["runtime"].(map[string]any)
	if !ok {
		return false
	}
	running, _ := runtime["running"].(bool)
	return running
}
