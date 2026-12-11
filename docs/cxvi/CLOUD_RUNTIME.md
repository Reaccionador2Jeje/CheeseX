# CXVI Cloud Linux Runtime

CXVI's cloud execution backend uses Cloudflare Containers controlled by Durable Objects. It does not require a CheeseX Node, a home PC, Docker on the user's device, or a phone acting as a server.

## Runtime model

- Workers is the public control plane.
- One Durable Object owns each CXVI tower.
- It starts a Cloudflare Container on demand from the managed `cloudflare/debian-trixie` image (Debian 13 / Trixie with Node.js 24).
- Debian is the first cloud image. Other distributions remain on the separate provider-backed queue until their images are published to Cloudflare's managed registry.
- Commands use argv arrays, bounded output, and a 60-second process timeout.
- Containers receive outbound Internet access for package managers; network egress may be billable.
- A container stops after five minutes of Durable Object inactivity. Completed commands attempt to save a filesystem snapshot; manual stop snapshots before destroying the instance.
- Snapshots are immutable, public beta, and expire 30 days after creation or last restore. They are not permanent backups; long-term data needs object storage such as R2/Tigris.

## API

Every endpoint requires `Authorization: Bearer $CXVI_TOKEN`.

Create and start a Debian tower:

```bash
curl -fsS -X POST "$CHEESEX_CONTROL_PLANE/v1/cxvi/linux/cloud-towers" \
  -H "Authorization: Bearer $CXVI_TOKEN" -H "Content-Type: application/json" \
  -d '{"tower_id":"123e4567-e89b-12d3-a456-426614174000","distro":"debian","cpu_milli":250,"memory_mib":1024}'
```

Run a command:

```bash
curl -fsS -X POST "$CHEESEX_CONTROL_PLANE/v1/cxvi/linux/cloud-towers/123e4567-e89b-12d3-a456-426614174000/exec" \
  -H "Authorization: Bearer $CXVI_TOKEN" -H "Content-Type: application/json" \
  -d '{"command":["uname","-a"]}'
```

Commands execute directly. To use shell syntax, explicitly call a shell, for example `["sh","-lc","command"]`.

Inspect, start, and stop:

```bash
curl -fsS "$CHEESEX_CONTROL_PLANE/v1/cxvi/linux/cloud-towers/123e4567-e89b-12d3-a456-426614174000" -H "Authorization: Bearer $CXVI_TOKEN"
curl -fsS -X POST "$CHEESEX_CONTROL_PLANE/v1/cxvi/linux/cloud-towers/123e4567-e89b-12d3-a456-426614174000/start" -H "Authorization: Bearer $CXVI_TOKEN"
curl -fsS -X POST "$CHEESEX_CONTROL_PLANE/v1/cxvi/linux/cloud-towers/123e4567-e89b-12d3-a456-426614174000/stop" -H "Authorization: Bearer $CXVI_TOKEN"
```

## Sizing

| Instance | vCPU | RAM | Disk |
|---|---:|---:|---:|
| basic | 0.25 | 1 GiB | 4 GB |
| standard-1 | 0.5 | 4 GiB | 8 GB |
| standard-2 | 1 | 6 GiB | 12 GB |
| standard-3 | 2 | 8 GiB | 16 GB |
| standard-4 | 4 | 12 GiB | 20 GB |

CXVI selects the smallest instance that meets both requested CPU and memory. Provisioned capacity can exceed the request.

## Cost and activation gate

Cloudflare's published pricing says Containers are not available on the Free plan. They require Workers Paid ($5 USD/month) and include monthly CPU, memory, and disk allowances; extra use and network egress may cost more. Do not enable this runtime in production until the account owner has checked the plan and billing settings. Reviewing or committing this code does not start a container.

## CheeseX API bridge

The existing Go CXVI API now forwards Linux tower start/stop/status/command operations to this Cloudflare runtime instead of calling Docker Engine on the local node. Set `CHEESEX_CXVI_TOKEN` to the same secret value configured as the Worker's `CXVI_TOKEN`. `CHEESEX_CXVI_CLOUD_URL` is optional; it defaults to the CheeseX Control Plane Worker URL. Neon remains the logical tower registry for the Go API. The direct Worker API above can also be called from a phone or other client without running the Go API.

## Deployment

1. Apply `migrations/0007_cxvi_cloud_linux_towers.sql` to Control Plane D1.
2. Deploy the Worker with its Durable Object binding and SQLite class migration in `wrangler.jsonc`.
3. Configure `CXVI_TOKEN` as a Worker secret.
4. Create a small Debian tower and test `uname -a`.
5. Check Cloudflare usage before increasing instance sizes.

The managed Debian image does not require a local Docker build. No always-on computer belonging to the user is involved.
