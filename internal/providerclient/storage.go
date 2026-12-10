package providerclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type StorageMembership struct {
	PoolID            string   `json:"pool_id"`
	PoolName          string   `json:"pool_name"`
	ReplicationFactor int      `json:"replication_factor"`
	S3Endpoint        string   `json:"s3_endpoint"`
	S3Bucket          string   `json:"s3_bucket"`
	S3Region          string   `json:"s3_region"`
	S3AccessKey       string   `json:"s3_access_key"`
	S3SecretKey       string   `json:"s3_secret_key"`
	RPCSecret         string   `json:"rpc_secret"`
	RPCPublicAddress  string   `json:"rpc_public_address"`
	Zone              string   `json:"zone"`
	CapacityBytes     int64    `json:"capacity_bytes"`
	BootstrapPeers    []string `json:"bootstrap_peers"`
	GarageNodeID      string   `json:"garage_node_id,omitempty"`
	Registered        bool     `json:"registered"`
}

type storageJoinResponse struct {
	StorageCluster StorageMembership `json:"storage_cluster"`
}

type storageRegisterResponse struct {
	ProviderID   string `json:"provider_id"`
	GarageNodeID string `json:"garage_node_id"`
	Status       string `json:"status"`
}

var garageNodeIDPattern = regexp.MustCompile("^[a-f0-9]{64}$")

func DefaultConfigPath(configPath string) (string, error) {
	if configPath != "" {
		return configPath, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "CheeseX", "provider.json"), nil
}

func DefaultGarageConfigPath(configPath string) (string, error) {
	dir, err := filepath.Abs(filepath.Dir(configPath))
	if err != nil {
		return "", err
	}
	if configPath == "" {
		userDir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(userDir, "CheeseX")
	}
	return filepath.Join(dir, "garage", "garage.toml"), nil
}

func JoinStorage(ctx context.Context, configPath, invitationCode string) (*StorageMembership, error) {
	path, err := DefaultConfigPath(configPath)
	if err != nil {
		return nil, err
	}
	if !regexp.MustCompile("^[a-fA-F0-9]{64}$").MatchString(invitationCode) {
		return nil, errors.New("storage invitation must be a 64-character one-time code")
	}
	creds, err := loadCredentials(path)
	if err != nil {
		return nil, fmt.Errorf("load provider credentials: %w", err)
	}
	base, err := normalizeControlPlane(creds.ControlPlane)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	var response storageJoinResponse
	endpoint := fmt.Sprintf("%s/v1/providers/%s/storage/invitations/accept", base, url.PathEscape(creds.ProviderID))
	if err := requestJSON(ctx, client, http.MethodPost, endpoint, creds.Token,
		map[string]string{"invitation_code": invitationCode}, &response); err != nil {
		return nil, fmt.Errorf("accept CheeseX Storage invitation: %w", err)
	}
	member := response.StorageCluster
	if member.PoolID == "" || !regexp.MustCompile("^[a-fA-F0-9]{64}$").MatchString(member.RPCSecret) ||
		member.S3Endpoint == "" || member.S3Bucket == "" || member.S3Region == "" ||
		!validRPCAddress(member.RPCPublicAddress) {
		return nil, errors.New("control plane returned an incomplete Garage membership configuration")
	}
	member.Registered = false
	creds.Storage = &member
	if err := saveCredentials(path, creds); err != nil {
		return nil, fmt.Errorf("save private Garage membership configuration: %w", err)
	}
	return &member, nil
}

func SyncStorageCredentials(ctx context.Context, configPath string) (*StorageMembership, error) {
	path, err := DefaultConfigPath(configPath)
	if err != nil {
		return nil, err
	}
	creds, err := loadCredentials(path)
	if err != nil {
		return nil, fmt.Errorf("load provider credentials: %w", err)
	}
	if creds.Storage == nil || !creds.Storage.Registered {
		return nil, errors.New("Garage node must be registered and the pool layout applied before syncing S3 credentials")
	}
	base, err := normalizeControlPlane(creds.ControlPlane)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	var response struct {
		Storage struct {
			S3Endpoint  string `json:"s3_endpoint"`
			S3Bucket    string `json:"s3_bucket"`
			S3Region    string `json:"s3_region"`
			S3AccessKey string `json:"s3_access_key"`
			S3SecretKey string `json:"s3_secret_key"`
		} `json:"storage"`
	}
	endpoint := fmt.Sprintf("%s/v1/providers/%s/storage/credentials/sync", base, url.PathEscape(creds.ProviderID))
	if err := requestJSON(ctx, client, http.MethodPost, endpoint, creds.Token, map[string]any{}, &response); err != nil {
		return nil, fmt.Errorf("sync CheeseX Storage credentials: %w", err)
	}
	value := response.Storage
	parsed, err := url.Parse(value.S3Endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Scheme == "http" && parsed.Hostname() != "localhost" && net.ParseIP(parsed.Hostname()) == nil) ||
		value.S3Bucket == "" || value.S3Region == "" || value.S3AccessKey == "" || value.S3SecretKey == "" {
		return nil, errors.New("Control Plane returned invalid or incomplete S3 credentials")
	}
	if parsed.Scheme == "http" {
		ip := net.ParseIP(parsed.Hostname())
		if parsed.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, errors.New("remote S3 endpoints must use HTTPS")
		}
	}
	creds.Storage.S3Endpoint = value.S3Endpoint
	creds.Storage.S3Bucket = value.S3Bucket
	creds.Storage.S3Region = value.S3Region
	creds.Storage.S3AccessKey = value.S3AccessKey
	creds.Storage.S3SecretKey = value.S3SecretKey
	if err := saveCredentials(path, creds); err != nil {
		return nil, fmt.Errorf("save synchronized Storage credentials: %w", err)
	}
	return creds.Storage, nil
}

func RegisterStorageNode(ctx context.Context, configPath, garageNodeID string) (*StorageMembership, error) {
	path, err := DefaultConfigPath(configPath)
	if err != nil {
		return nil, err
	}
	garageNodeID = strings.ToLower(strings.TrimSpace(garageNodeID))
	if !garageNodeIDPattern.MatchString(garageNodeID) {
		return nil, errors.New("Garage node ID must be the 64-character identifier printed by /garage node id")
	}
	creds, err := loadCredentials(path)
	if err != nil {
		return nil, fmt.Errorf("load provider credentials: %w", err)
	}
	if creds.Storage == nil {
		return nil, errors.New("provider has not accepted a storage invitation; run cheesex-node storage join first")
	}
	base, err := normalizeControlPlane(creds.ControlPlane)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	var response storageRegisterResponse
	endpoint := fmt.Sprintf("%s/v1/providers/%s/storage/register", base, url.PathEscape(creds.ProviderID))
	if err := requestJSON(ctx, client, http.MethodPost, endpoint, creds.Token,
		map[string]string{"garage_node_id": garageNodeID}, &response); err != nil {
		return nil, fmt.Errorf("register Garage node with CheeseX: %w", err)
	}
	creds.Storage.GarageNodeID = garageNodeID
	creds.Storage.Registered = true
	if err := saveCredentials(path, creds); err != nil {
		return nil, fmt.Errorf("save storage membership: %w", err)
	}
	return creds.Storage, nil
}

func ApplyStorageEnvironment(configPath string) error {
	path, err := DefaultConfigPath(configPath)
	if err != nil {
		return err
	}
	creds, err := loadCredentials(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read provider configuration for Storage: %w", err)
	}
	if creds.Storage == nil {
		return nil
	}
	member := creds.Storage
	if member.S3AccessKey == "" && member.S3SecretKey == "" {
		return nil // pool layout is active, but the operator has not provisioned this member's S3 key yet
	}
	if member.S3Endpoint == "" || member.S3AccessKey == "" || member.S3SecretKey == "" ||
		member.S3Bucket == "" || member.S3Region == "" {
		return errors.New("saved CheeseX Storage S3 credentials are incomplete")
	}
	values := map[string]string{
		"CHEESEX_GARAGE_ENDPOINT": member.S3Endpoint,
		"CHEESEX_GARAGE_ACCESS_KEY": member.S3AccessKey,
		"CHEESEX_GARAGE_SECRET_KEY": member.S3SecretKey,
		"CHEESEX_GARAGE_BUCKET": member.S3Bucket,
		"CHEESEX_GARAGE_REGION": member.S3Region,
	}
	for key, value := range values {
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return nil
}

func WriteGarageConfig(configPath, output, metadataDir, dataDir string) error {
	path, err := DefaultConfigPath(configPath)
	if err != nil {
		return err
	}
	creds, err := loadCredentials(path)
	if err != nil {
		return fmt.Errorf("load provider credentials: %w", err)
	}
	member := creds.Storage
	if member == nil || member.RPCSecret == "" {
		return errors.New("provider has not accepted a Storage invitation; run cheesex-node storage join first")
	}
	if !validRPCAddress(member.RPCPublicAddress) ||
		!regexp.MustCompile("^[a-fA-F0-9]{64}$").MatchString(member.RPCSecret) {
		return errors.New("saved Garage cluster configuration is invalid")
	}
	if member.ReplicationFactor != 1 && member.ReplicationFactor != 3 {
		return errors.New("unsupported Garage replication factor in invitation")
	}
	if metadataDir == "" {
		metadataDir = "/var/lib/garage/meta"
	}
	if dataDir == "" {
		dataDir = "/var/lib/garage/data"
	}
	if output == "" {
		output, err = DefaultGarageConfigPath(configPath)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(output), 0700); err != nil {
		return err
	}

	peers := make([]string, 0, len(member.BootstrapPeers))
	for _, peer := range member.BootstrapPeers {
		id, address, ok := strings.Cut(peer, "@")
		if !ok || !garageNodeIDPattern.MatchString(id) || !validRPCAddress(address) {
			return fmt.Errorf("invalid bootstrap peer returned by Control Plane: %q", peer)
		}
		peers = append(peers, strconv.Quote(peer))
	}

	var builder strings.Builder
	builder.WriteString("# Generated by cheesex-node storage config. Keep this file private (mode 0600).\n")
	fmt.Fprintf(&builder, "metadata_dir = %s\n", strconv.Quote(metadataDir))
	fmt.Fprintf(&builder, "data_dir = %s\n", strconv.Quote(dataDir))
	fmt.Fprintf(&builder, "metadata_snapshots_dir = %s\n", strconv.Quote(filepath.Join(metadataDir, "snapshots")))
	builder.WriteString("metadata_auto_snapshot_interval = \"6h\"\n")
	builder.WriteString("db_engine = \"sqlite\"\n\n")
	fmt.Fprintf(&builder, "replication_factor = %d\n", member.ReplicationFactor)
	builder.WriteString("rpc_bind_addr = \"[::]:3901\"\n")
	fmt.Fprintf(&builder, "rpc_public_addr = %s\n", strconv.Quote(member.RPCPublicAddress))
	fmt.Fprintf(&builder, "rpc_secret = %s\n", strconv.Quote(member.RPCSecret))
	if len(peers) > 0 {
		builder.WriteString("bootstrap_peers = [\n")
		for _, peer := range peers {
			fmt.Fprintf(&builder, "  %s,\n", peer)
		}
		builder.WriteString("]\n")
	}
	builder.WriteString("\n[s3_api]\n")
	builder.WriteString("api_bind_addr = \"127.0.0.1:3900\"\n")
	fmt.Fprintf(&builder, "s3_region = %s\n", strconv.Quote(member.S3Region))
	fmt.Fprintf(&builder, "public_endpoint = %s\n", strconv.Quote(member.S3Endpoint))

	tmp, err := os.CreateTemp(filepath.Dir(output), ".garage-*.toml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(builder.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, output); err != nil {
		return err
	}
	return nil
}

func WriteGarageComposeEnv(configPath, output, metadataHostDir, dataHostDir string) error {
	providerPath, err := DefaultConfigPath(configPath)
	if err != nil {
		return err
	}
	creds, err := loadCredentials(providerPath)
	if err != nil {
		return fmt.Errorf("load provider credentials: %w", err)
	}
	member := creds.Storage
	if member == nil || member.RPCSecret == "" {
		return errors.New("provider has not accepted a complete Storage invitation")
	}
	garageConfig, err := DefaultGarageConfigPath(configPath)
	if err != nil {
		return err
	}
	garageConfig, err = filepath.Abs(garageConfig)
	if err != nil {
		return err
	}
	if metadataHostDir == "" {
		metadataHostDir = filepath.Join(filepath.Dir(garageConfig), "meta")
	}
	if dataHostDir == "" {
		dataHostDir = filepath.Join(filepath.Dir(garageConfig), "data")
	}
	metadataHostDir, err = filepath.Abs(metadataHostDir)
	if err != nil {
		return err
	}
	dataHostDir, err = filepath.Abs(dataHostDir)
	if err != nil {
		return err
	}
	if output == "" {
		output = filepath.Join(filepath.Dir(garageConfig), "compose.env")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0700); err != nil {
		return err
	}

	var builder strings.Builder
	fmt.Fprintf(&builder, "CHEESEX_GARAGE_CONFIG=%s\n", strconv.Quote(garageConfig))
	fmt.Fprintf(&builder, "CHEESEX_GARAGE_META_DIR=%s\n", strconv.Quote(metadataHostDir))
	fmt.Fprintf(&builder, "CHEESEX_GARAGE_DATA_DIR=%s\n", strconv.Quote(dataHostDir))

	tmp, err := os.CreateTemp(filepath.Dir(output), ".garage-compose-*.env")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(builder.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, output); err != nil {
		return err
	}
	return nil
}

func validRPCAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port != "3901" {
		return false
	}
	return true
}

func storageHeartbeat(ctx context.Context, client *http.Client, creds credentials) error {
	if creds.Storage == nil || !creds.Storage.Registered {
		return nil
	}
	endpoint := fmt.Sprintf("%s/v1/providers/%s/storage/heartbeat",
		strings.TrimRight(creds.ControlPlane, "/"), url.PathEscape(creds.ProviderID))
	if err := requestJSON(ctx, client, http.MethodPost, endpoint, creds.Token, map[string]any{}, nil); err != nil {
		return fmt.Errorf("storage heartbeat: %w", err)
	}
	return nil
}
