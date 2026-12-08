ALTER TABLE providers ADD COLUMN platform TEXT NOT NULL DEFAULT 'unknown';
CREATE INDEX IF NOT EXISTS idx_providers_platform ON providers(platform);
