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
- `GET /v1/linux/distros`: list the allowlisted Linux container distributions.
- `PUT /v1/towers/{id}/linux`: select a Linux distribution for a tower.
- `POST /v1/towers/{id}/linux/start`: pull (if needed) and start its Linux container on the node receiving the request.
- `POST /v1/towers/{id}/linux/stop`: stop the local Linux container without deleting it.
- `GET /v1/towers/{id}/linux/runtime`: inspect the local Docker container.
- `DELETE /v1/towers/{id}/linux/container`: remove the local container so the tower can be recreated with another distro.

Create request example:

```json
{
  "name": "atdev-shared",
  "mode": "shared",
  "capacity": { "cpu_milli": 8000, "memory_mib": 8192 }
}
```

Dedicated towers require `owner_service_id`; shared towers reject it. CPU uses millicores (1000 = one logical CPU), memory uses MiB. Allocation is serialized with a PostgreSQL row lock so concurrent requests cannot over-allocate one tower. Each create/allocation/Linux selection operation writes an audit event in the same transaction.

Select a distribution:

```json
{
  "distro": "ubuntu"
}
```

The initial allowlist maps `ubuntu`, `debian`, `alpine`, `fedora`, and `arch` to fixed image references maintained by CheeseX. Clients cannot submit arbitrary image names. Apply `migrations/cxvi/0002_linux_towers.sql` to the CXVI Neon database before using this endpoint.

## Scope and safety

A tower is a logical capacity boundary, not a machine merger. Linux selection records a container profile with status `selected`; it does not yet start Docker or claim the distro is running. Allocations are quotas; this release does not combine physical RAM or execute remote tasks. Provider placement, job delivery, container startup, and runtime status reporting remain subsequent milestones. The authenticated Go CXVI API is currently node-local; public Worker integration and remote provider dispatch are not included. The start/stop/runtime endpoints operate on the Docker Engine of the CheeseX Node that receives the request; they do not yet schedule to another provider. Containers have CPU/RAM limits, no published ports, a writable container filesystem for package installation, dropped Linux capabilities, a PID limit, and Docker bridge networking for outbound package downloads.

Example lifecycle (the Go API is loopback-only by default):

```bash
export CXVI_URL="http://127.0.0.1:9780"
export CXVI_TOKEN="your-CHEESEX_CXVI_TOKEN"

curl -fsS "$CXVI_URL/v1/linux/distros" \
  -H "Authorization: Bearer $CXVI_TOKEN"

curl -fsS -X PUT "$CXVI_URL/v1/towers/TOWER_ID/linux" \
  -H "Authorization: Bearer $CXVI_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"distro":"ubuntu"}'

curl -fsS -X POST "$CXVI_URL/v1/towers/TOWER_ID/linux/start" \
  -H "Authorization: Bearer $CXVI_TOKEN"

curl -fsS "$CXVI_URL/v1/towers/TOWER_ID/linux/runtime" \
  -H "Authorization: Bearer $CXVI_TOKEN"

curl -fsS -X POST "$CXVI_URL/v1/towers/TOWER_ID/linux/stop" \
  -H "Authorization: Bearer $CXVI_TOKEN"
```

To change a distro, remove the old container first with `DELETE /v1/towers/{id}/linux/container`, then select the new distro and start it again. The selected image is pulled by Docker on first start. Make sure Docker Engine is installed and running on the same node that serves the API, and that the node has outbound network access for image pulls.
