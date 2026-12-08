CREATE TABLE IF NOT EXISTS hosting_sites (
  id TEXT PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'created' CHECK (status IN ('created', 'deploying', 'active', 'failed')),
  active_version TEXT,
  active_deployment_id TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hosting_sites_status ON hosting_sites(status);

CREATE TABLE IF NOT EXISTS hosting_deployments (
  id TEXT PRIMARY KEY,
  site_id TEXT NOT NULL REFERENCES hosting_sites(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('static', 'docker')),
  status TEXT NOT NULL CHECK (status IN ('queued', 'deploying', 'active', 'failed')),
  version TEXT,
  config_json TEXT,
  error_message TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hosting_deployments_site ON hosting_deployments(site_id, created_at);

CREATE TABLE IF NOT EXISTS provider_jobs (
  id TEXT PRIMARY KEY,
  deployment_id TEXT NOT NULL REFERENCES hosting_deployments(id) ON DELETE CASCADE,
  workload_kind TEXT NOT NULL,
  payload_json TEXT NOT NULL,
  provider_id TEXT REFERENCES providers(id),
  status TEXT NOT NULL CHECK (status IN ('queued', 'claimed', 'running', 'succeeded', 'failed')),
  message TEXT,
  claimed_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_provider_jobs_queue ON provider_jobs(status, created_at);
CREATE INDEX IF NOT EXISTS idx_provider_jobs_provider ON provider_jobs(provider_id, status);
