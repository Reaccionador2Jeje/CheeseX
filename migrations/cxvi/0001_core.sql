-- CXVI Core schema. Applied to the dedicated CheeseX-CXVI Neon project.
-- CPU is measured in millicores (1000 = one logical CPU); memory in MiB.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS cxvi_towers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(96) NOT NULL UNIQUE,
    mode VARCHAR(16) NOT NULL CHECK (mode IN ('shared', 'dedicated')),
    status VARCHAR(20) NOT NULL DEFAULT 'provisioning'
        CHECK (status IN ('provisioning', 'active', 'degraded', 'deleting')),
    owner_service_id VARCHAR(128),
    capacity_cpu_milli BIGINT NOT NULL CHECK (capacity_cpu_milli > 0),
    capacity_memory_mib BIGINT NOT NULL CHECK (capacity_memory_mib > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (mode = 'shared' AND owner_service_id IS NULL)
        OR (mode = 'dedicated' AND owner_service_id IS NOT NULL)
    )
);

CREATE INDEX IF NOT EXISTS cxvi_towers_status_idx ON cxvi_towers(status);
CREATE INDEX IF NOT EXISTS cxvi_towers_owner_idx
    ON cxvi_towers(owner_service_id) WHERE owner_service_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS cxvi_tower_members (
    tower_id UUID NOT NULL REFERENCES cxvi_towers(id) ON DELETE CASCADE,
    node_id VARCHAR(128) NOT NULL,
    zone VARCHAR(96),
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tower_id, node_id)
);

CREATE INDEX IF NOT EXISTS cxvi_tower_members_node_idx ON cxvi_tower_members(node_id);

CREATE TABLE IF NOT EXISTS cxvi_tower_allocations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tower_id UUID NOT NULL REFERENCES cxvi_towers(id) ON DELETE CASCADE,
    service_id VARCHAR(128) NOT NULL,
    cpu_milli BIGINT NOT NULL CHECK (cpu_milli > 0),
    memory_mib BIGINT NOT NULL CHECK (memory_mib > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tower_id, service_id)
);

CREATE INDEX IF NOT EXISTS cxvi_allocations_service_idx
    ON cxvi_tower_allocations(service_id);

CREATE TABLE IF NOT EXISTS cxvi_tower_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tower_id UUID NOT NULL REFERENCES cxvi_towers(id) ON DELETE CASCADE,
    event_type VARCHAR(64) NOT NULL,
    actor_service_id VARCHAR(128),
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS cxvi_tower_events_tower_time_idx
    ON cxvi_tower_events(tower_id, created_at DESC);
