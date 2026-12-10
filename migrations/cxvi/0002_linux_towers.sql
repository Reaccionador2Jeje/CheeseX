-- Linux container profile selected for each CXVI tower.
ALTER TABLE cxvi_towers
    ADD COLUMN IF NOT EXISTS linux_distro VARCHAR(32),
    ADD COLUMN IF NOT EXISTS linux_version VARCHAR(32),
    ADD COLUMN IF NOT EXISTS linux_image VARCHAR(255),
    ADD COLUMN IF NOT EXISTS linux_status VARCHAR(20) NOT NULL DEFAULT 'not_selected',
    ADD COLUMN IF NOT EXISTS linux_container_id VARCHAR(128);

ALTER TABLE cxvi_towers
    DROP CONSTRAINT IF EXISTS cxvi_towers_linux_status_check;

ALTER TABLE cxvi_towers
    ADD CONSTRAINT cxvi_towers_linux_status_check
    CHECK (linux_status IN ('not_selected', 'selected', 'queued', 'running', 'stopped', 'failed'));

ALTER TABLE cxvi_towers
    DROP CONSTRAINT IF EXISTS cxvi_towers_linux_profile_check;

ALTER TABLE cxvi_towers
    ADD CONSTRAINT cxvi_towers_linux_profile_check
    CHECK (
      (linux_distro IS NULL AND linux_version IS NULL AND linux_image IS NULL AND linux_status = 'not_selected')
      OR
      (linux_distro IS NOT NULL AND linux_version IS NOT NULL AND linux_image IS NOT NULL AND linux_status <> 'not_selected')
    );
