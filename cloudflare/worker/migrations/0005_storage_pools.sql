CREATE TABLE IF NOT EXISTS storage_pools (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  replication_factor INTEGER NOT NULL CHECK (replication_factor IN (1, 3)),
  s3_endpoint TEXT NOT NULL,
  s3_bucket TEXT NOT NULL,
  s3_region TEXT NOT NULL DEFAULT 'garage',
  rpc_secret_ciphertext TEXT NOT NULL,
  rpc_secret_iv TEXT NOT NULL,
  layout_version INTEGER NOT NULL DEFAULT 0 CHECK (layout_version >= 0),
  status TEXT NOT NULL DEFAULT 'forming' CHECK (status IN ('forming', 'active', 'disabled')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_storage_pools_status ON storage_pools(status);

CREATE TABLE IF NOT EXISTS storage_invites (
  id TEXT PRIMARY KEY,
  pool_id TEXT NOT NULL REFERENCES storage_pools(id) ON DELETE CASCADE,
  provider_id TEXT NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  zone TEXT NOT NULL,
  rpc_address TEXT NOT NULL,
  capacity_bytes INTEGER NOT NULL CHECK (capacity_bytes > 0),
  s3_credentials_ciphertext TEXT,
  s3_credentials_iv TEXT,
  expires_at TEXT NOT NULL,
  consumed_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_storage_invites_provider_expiry
  ON storage_invites(provider_id, consumed_at, expires_at);

CREATE TABLE IF NOT EXISTS storage_members (
  id TEXT PRIMARY KEY,
  pool_id TEXT NOT NULL REFERENCES storage_pools(id) ON DELETE CASCADE,
  provider_id TEXT NOT NULL UNIQUE REFERENCES providers(id) ON DELETE CASCADE,
  garage_node_id TEXT UNIQUE,
  rpc_address TEXT NOT NULL,
  zone TEXT NOT NULL,
  capacity_bytes INTEGER NOT NULL CHECK (capacity_bytes > 0),
  s3_credentials_ciphertext TEXT,
  s3_credentials_iv TEXT,
  status TEXT NOT NULL DEFAULT 'provisioning'
    CHECK (status IN ('provisioning', 'pending_layout', 'active', 'removed')),
  last_seen_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(pool_id, garage_node_id)
);
CREATE INDEX IF NOT EXISTS idx_storage_members_pool_status
  ON storage_members(pool_id, status);
CREATE INDEX IF NOT EXISTS idx_storage_members_last_seen
  ON storage_members(pool_id, last_seen_at);
