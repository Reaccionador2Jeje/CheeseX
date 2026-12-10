# CXVI Persistence and API

CXVI (CheeseX Virtual Infrastructure) stores logical tower boundaries in the dedicated Neon PostgreSQL project. The Go domain model remains provider-independent; the PostgreSQL adapter is an implementation detail of the Control Plane.

## Configuration

Set these variables only on the trusted Control Plane process:

- `DATABASE_URL`: Neon PostgreSQL connection string for the `cheesex_cxvi` database. Keep it private.
- `CHEESEX_CXVI_TOKEN`: long random bearer token required by every tower API route.

If either setting is absent, the CXVI API remains disabled and returns HTTP 503. A configured token without a reachable database fails closed with HTTP 503.

## API

All routes require `Authorization: Bearer $CHEESEX_CXVI_TOKEN`.

- `POST /v1/towers`: create a shared or dedicated logical tower.
- `GET /v1/towers`: list towers.
- `GET /v1/towers/{id}`: retrieve a tower, its members and allocations.
- `POST /v1/towers/{id}/allocations`: reserve a service's logical CPU and memory quota.

Create request example:

```json
{
  "name": "atdev-shared",
  "mode": "shared",
  "capacity": { "cpu_milli": 8000, "memory_mib": 8192 }
}
```

Dedicated towers require `owner_service_id`; shared towers reject it. CPU uses millicores (1000 = one logical CPU), memory uses MiB. Allocation is serialized with a PostgreSQL row lock so concurrent requests cannot over-allocate one tower. Each create/allocation operation writes an audit event in the same transaction.

## Scope and safety

A tower is a logical capacity boundary, not a machine merger. Allocations are quotas; this release does not deploy workloads, combine physical RAM, or make provider nodes execute remote tasks. Provider membership and scheduler placement integration are subsequent milestones.
