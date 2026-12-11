// Package ubicloud provides a small, safe client for Ubicloud's public REST API.
package ubicloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.ubicloud.com"

var (
	ErrMissingConfig = errors.New("Ubicloud project, location, and API token are required")
	ErrProvisioningDisabled = errors.New("Ubicloud VM provisioning is disabled; explicitly enable it only after reviewing billing")
)

type Config struct {
	BaseURL string
	ProjectID string
	Location string
	Token string
	// AllowProvisioning is deliberately false by default because creating a VM can incur charges.
	AllowProvisioning bool
	HTTPClient *http.Client
}

type Client struct {
	baseURL string
	projectID string
	location string
	token string
	allowProvisioning bool
	http *http.Client
}

type VM struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Location string `json:"location"`
	State string `json:"state"`
	Size string `json:"size"`
	BootImage string `json:"boot_image"`
	IPv4 string `json:"ip4"`
	IPv6 string `json:"ip6"`
	IPv4Enabled bool `json:"ip4_enabled"`
	StorageSizeGiB int `json:"storage_size_gib"`
	UnixUser string `json:"unix_user"`
}

type VMList struct {
	Count int `json:"count"`
	Items []VM `json:"items"`
}

type CreateVMRequest struct {
	BootImage string `json:"boot_image,omitempty"`
	InitScript string `json:"init_script,omitempty"`
	EnableIPv4 bool `json:"enable_ip4,omitempty"`
	PublicKey string `json:"public_key"`
	Size string `json:"size,omitempty"`
	StorageSizeGiB int `json:"storage_size,omitempty"`
	UnixUser string `json:"unix_user,omitempty"`
}

func New(config Config) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if base == "" { base = DefaultBaseURL }
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname()))) {
		return nil, errors.New("Ubicloud API URL must use HTTPS (HTTP is allowed only for localhost tests)")
	}
	if strings.TrimSpace(config.ProjectID) == "" || strings.TrimSpace(config.Location) == "" || strings.TrimSpace(config.Token) == "" {
		return nil, ErrMissingConfig
	}
	client := config.HTTPClient
	if client == nil { client = &http.Client{Timeout: 30 * time.Second} }
	return &Client{
		baseURL: base, projectID: strings.TrimSpace(config.ProjectID),
		location: strings.TrimSpace(config.Location), token: strings.TrimSpace(config.Token),
		allowProvisioning: config.AllowProvisioning, http: client,
	}, nil
}

func FromEnv() (*Client, error) {
	return New(Config{
		BaseURL: os.Getenv("UBICLOUD_API_URL"),
		ProjectID: os.Getenv("UBICLOUD_PROJECT_ID"),
		Location: os.Getenv("UBICLOUD_LOCATION"),
		Token: os.Getenv("UBICLOUD_API_TOKEN"),
		// Provisioning is never enabled implicitly from environment variables.
	})
}

func isLoopback(host string) bool {
	if host == "localhost" { return true }
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *Client) vmCollectionPath() string {
	return "/project/" + url.PathEscape(c.projectID) + "/location/" + url.PathEscape(c.location) + "/vm"
}

func (c *Client) vmPath(reference string) (string, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" { return "", errors.New("VM reference is required") }
	return c.vmCollectionPath() + "/" + url.PathEscape(reference), nil
}

func (c *Client) do(ctx context.Context, method, path string, input any, output any) error {
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil { return fmt.Errorf("encode Ubicloud request: %w", err) }
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil { return fmt.Errorf("build Ubicloud request: %w", err) }
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if input != nil { req.Header.Set("Content-Type", "application/json") }
	resp, err := c.http.Do(req)
	if err != nil { return fmt.Errorf("call Ubicloud API: %w", err) }
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil { return fmt.Errorf("read Ubicloud response: %w", err) }
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Ubicloud API returned HTTP %d: %s", resp.StatusCode, ubicloudError(raw))
	}
	if output != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, output); err != nil { return fmt.Errorf("decode Ubicloud response: %w", err) }
	}
	return nil
}

func ubicloudError(raw []byte) string {
	var payload struct { Error struct { Message string `json:"message"` } `json:"error"` }
	if json.Unmarshal(raw, &payload) == nil && payload.Error.Message != "" { return payload.Error.Message }
	return strings.TrimSpace(string(raw))
}

func (c *Client) ListVMs(ctx context.Context) (VMList, error) {
	var result VMList
	err := c.do(ctx, http.MethodGet, c.vmCollectionPath(), nil, &result)
	return result, err
}

func (c *Client) GetVM(ctx context.Context, reference string) (VM, error) {
	path, err := c.vmPath(reference)
	if err != nil { return VM{}, err }
	var result VM
	err = c.do(ctx, http.MethodGet, path, nil, &result)
	return result, err
}

// CreateVM creates billable infrastructure. It is blocked unless AllowProvisioning
// was explicitly set in code after the account owner reviewed current pricing.
func (c *Client) CreateVM(ctx context.Context, reference string, input CreateVMRequest) (VM, error) {
	if !c.allowProvisioning { return VM{}, ErrProvisioningDisabled }
	if strings.TrimSpace(input.PublicKey) == "" { return VM{}, errors.New("a public SSH key is required") }
	path, err := c.vmPath(reference)
	if err != nil { return VM{}, err }
	var result VM
	err = c.do(ctx, http.MethodPost, path, input, &result)
	return result, err
}

func (c *Client) StartVM(ctx context.Context, reference string) (VM, error) {
	return c.vmAction(ctx, reference, "start")
}

func (c *Client) StopVM(ctx context.Context, reference string) (VM, error) {
	return c.vmAction(ctx, reference, "stop")
}

func (c *Client) vmAction(ctx context.Context, reference, action string) (VM, error) {
	path, err := c.vmPath(reference)
	if err != nil { return VM{}, err }
	var result VM
	err = c.do(ctx, http.MethodPost, path+"/"+action, nil, &result)
	return result, err
}

// DeleteVM is destructive and is intentionally not exposed by the first CXVI integration.
func (c *Client) DeleteVM(ctx context.Context, reference string) error {
	path, err := c.vmPath(reference)
	if err != nil { return err }
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
