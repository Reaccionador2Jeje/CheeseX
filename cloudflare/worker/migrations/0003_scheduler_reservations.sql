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
