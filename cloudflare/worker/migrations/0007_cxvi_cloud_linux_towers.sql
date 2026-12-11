CREATE TABLE IF NOT EXISTS cxvi_cloud_linux_towers (
  tower_id TEXT PRIMARY KEY,
  distro TEXT NOT NULL CHECK (distro = 'debian'),
  cpu_milli INTEGER NOT NULL CHECK (cpu_milli BETWEEN 50 AND 4000),
  memory_mib INTEGER NOT NULL CHECK (memory_mib BETWEEN 128 AND 12288),
  instance_type TEXT NOT NULL CHECK (instance_type IN ('basic','standard-1','standard-2','standard-3','standard-4')),
  status TEXT NOT NULL CHECK (status IN ('starting','running','stopped','failed')),
  snapshot_id TEXT,
  snapshot_size_bytes INTEGER,
  last_error TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cxvi_cloud_linux_status ON cxvi_cloud_linux_towers(status, updated_at);
