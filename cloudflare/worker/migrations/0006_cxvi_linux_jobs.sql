CREATE TABLE IF NOT EXISTS cxvi_linux_jobs (
  id TEXT PRIMARY KEY,
  provider_id TEXT NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  tower_id TEXT NOT NULL,
  distro TEXT NOT NULL CHECK (distro IN ('ubuntu','debian','alpine','fedora','arch')),
  image TEXT NOT NULL,
  cpu_milli INTEGER NOT NULL CHECK (cpu_milli >= 100 AND cpu_milli <= 64000),
  memory_mib INTEGER NOT NULL CHECK (memory_mib >= 64 AND memory_mib <= 262144),
  status TEXT NOT NULL CHECK (status IN ('queued','claimed','running','succeeded','failed')),
  message TEXT,
  container_id TEXT,
  claimed_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cxvi_linux_jobs_queue
  ON cxvi_linux_jobs(status, created_at);
CREATE INDEX IF NOT EXISTS idx_cxvi_linux_jobs_provider
  ON cxvi_linux_jobs(provider_id, status);
CREATE INDEX IF NOT EXISTS idx_cxvi_linux_jobs_tower
  ON cxvi_linux_jobs(tower_id, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_cxvi_linux_jobs_one_active_tower
  ON cxvi_linux_jobs(tower_id) WHERE status IN ('queued','claimed','running');
