CREATE TABLE IF NOT EXISTS providers (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  platform TEXT NOT NULL DEFAULT 'unknown',
  token_hash TEXT NOT NULL,
  cpu_total INTEGER NOT NULL CHECK (cpu_total > 0),
  cpu_available INTEGER NOT NULL CHECK (cpu_available > 0 AND cpu_available <= cpu_total),
  memory_total_mb INTEGER NOT NULL CHECK (memory_total_mb > 0),
  memory_available_mb INTEGER NOT NULL CHECK (memory_available_mb > 0 AND memory_available_mb <= memory_total_mb),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_providers_updated_at ON providers(updated_at);

CREATE TABLE IF NOT EXISTS reservations (
  id TEXT PRIMARY KEY,
  provider_id TEXT NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  service_id TEXT NOT NULL,
  cpu_cores INTEGER NOT NULL CHECK (cpu_cores > 0),
  memory_mb INTEGER NOT NULL CHECK (memory_mb > 0),
  status TEXT NOT NULL CHECK (status IN ('reserved', 'released')),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_reservations_provider_status_expiry
  ON reservations(provider_id, status, expires_at);
