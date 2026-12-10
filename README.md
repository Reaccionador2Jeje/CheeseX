# CheeseX

**CheeseX** is an open-source distributed digital server infrastructure. Independent providers contribute capacity from computers they own and explicitly enroll, forming a shared network that users can consume as cloud services.

CheeseX is designed as a distributed cloud platform: compute, containers, storage, databases, hosting, private networking and multi-node clusters. Docker is one workload runtime. PC virtual machines and desktop-PC emulation are out of scope; those belong to the separate QORVEX project.

## Platform services

| Service | Purpose | Stage |
|---|---|---|
| CheeseX Containers | Docker-based container workloads | Foundation |
| CheeseX Compute | CPU and memory capacity allocation | Foundation |
| CheeseX Storage | Distributed persistent storage | Planned |
| CheeseX Database | Managed database services | Planned |
| CheeseX Hosting | Static websites and Docker application hosting | First implementation |
| CheeseX Networks | Private connectivity between services | Planned |
| CheeseX Clusters | Multi-node distributed applications | Planned |

## Current implementation

- Go-based CheeseX Node for Linux, Windows, macOS and Android (Termux on ARM64).
- Garage-backed versioned static-site storage using its S3-compatible API, authenticated node uploads, active-version metadata and a separate read-only public file listener.
- Persistent provider registry in Cloudflare D1 for the public Control Plane; JSON registry remains available for the local Go development API.
- Enrollment protected by a control-plane bootstrap secret.
- Per-provider random bearer tokens; only token hashes are stored.
- Heartbeats update CPU and memory capacity.
- Providers are considered offline after 90 seconds without a heartbeat.
- Scheduler selects an enrolled, online provider with a fresh heartbeat and enough free CPU and memory.
- Service catalog and HTTP API.

The scheduler supports placement previews and **time-limited CPU/RAM reservations**. Reservations are stored in D1, account for existing active reservations, reject Android-only providers for Docker workload placement, and expire automatically for capacity calculations. Reservation creation, inspection and release require the operator-configured `SCHEDULER_TOKEN`. This is still not remote deployment: providers do not yet receive or execute workloads.

## Architecture

- **Control plane:** API, provider enrollment, registry, service catalog and scheduler.
- **Provider nodes:** PC agents and Android Termux agents report capacity; Android providers are currently capacity-reporting nodes, not Docker workload hosts.
- **Storage layer:** Garage object storage accessed through its S3 API; CheeseX keeps site identity, path validation, active-version metadata and node/API authorization.
- **Workload layer:** containers, compute services, storage, databases, hosting and private networks.
- **Dashboard:** public Cloudflare Worker dashboard for service catalog and provider network status.

## CheeseX CLI (NPM)

The official NPM package is `cheesex-cli`. It installs two commands on Node.js 20+:

- `cheesex`: JavaScript CLI for the Control Plane and local node API.
- `cheesex-node`: native Go provider agent, downloaded automatically for the current OS/architecture from the matching GitHub Release and verified with SHA-256.

Install both commands without cloning the repository or installing Go:

```sh
npm install --global cheesex-cli
cheesex --version
cheesex help
cheesex-node version
cheesex-node doctor
```

Supported native binaries: Linux x64/ARM64, Windows x64/ARM64, macOS x64/ARM64 and Android ARM64 (Termux). The package postinstall downloads the version-matched release asset; a matching GitHub Release must exist.

Commands currently available:

```sh
cheesex update-self
cheesex api status
cheesex node status
cheesex providers list
cheesex services
```

CheeseX Public Control Plane is hosted on Cloudflare Workers at `https://cheesex-control-plane.cristopheriguaran-7.workers.dev`. CLI 0.1.1 and newer use this endpoint by default. Override `CHEESEX_API_URL` for a self-hosted or local Control Plane:

```sh
CHEESEX_API_URL=http://127.0.0.1:9780 cheesex api status
```

Run `cheesex update-self` to install the latest published version globally through NPM. This command requires the package to be published and NPM to be available. The CLI is a client for the Control Plane; it does not run workloads locally or bypass provider authorization. The NPM package source lives in `package.json` and `bin/cheesex.js`.

### Android provider (Termux)

On an ARM64 Android device with Termux installed:

```sh
pkg update && pkg upgrade
pkg install nodejs-lts
npm install --global cheesex-cli
cheesex-node version
export CHEESEX_ENROLLMENT_TOKEN="YOUR_BOOTSTRAP_SECRET"
cheesex-node connect --name "my-android-provider"
```

Keep Termux running and configure Android battery settings to avoid restricting Termux in the background. Android providers remain registered while offline, but contribute compute only while the device is awake and the agent is connected. Docker-based container hosting on Android is not enabled; Android is initially a capacity-reporting provider.

## Run locally

Requires Go 1.23 or newer.

```sh
go mod tidy
go test ./...
go build -o cheesex-node ./cmd/cheesex-node
./cheesex-node doctor
```

Start the local API:

```sh
export CHEESEX_ENROLLMENT_TOKEN="$(openssl rand -hex 32)"
./cheesex-node serve
```

On Windows PowerShell, set `$env:CHEESEX_ENROLLMENT_TOKEN` before starting the service.

The administration API listens on `127.0.0.1:9780` by default. Registry data is stored in the user's configuration directory under `CheeseX/registry.json`. Set `CHEESEX_STATE_DIR` to choose another state directory. CheeseX Storage requires a reachable Garage S3 endpoint and the CHEESEX_GARAGE_* settings documented below. Set CHEESEX_STORAGE_TOKEN to a long random value before using the upload and publish endpoints. The default maximum static asset size is 10 MiB.

## Connect a provider to CheeseX Cloud

Before deploying the updated Worker, apply the D1 migrations from `cloudflare/worker` with `npx wrangler d1 migrations apply cheesex-control-plane --remote`, then deploy with `npx wrangler deploy`. Configure both `ENROLLMENT_TOKEN` and `SCHEDULER_TOKEN` as Worker secrets. Keep the scheduler token private; it authorizes capacity reservation and release. The provider agent connects outbound to the public Control Plane over HTTPS. It does not open an inbound port and does not expose the local Node API to the Internet.

1. Configure the Cloudflare Worker secret `ENROLLMENT_TOKEN` for the Control Plane. Keep this bootstrap secret private.
2. Enroll and connect this computer. The native agent is installed by NPM, so no Go toolchain or repository clone is needed:

   ```sh
   export CHEESEX_ENROLLMENT_TOKEN="YOUR_BOOTSTRAP_SECRET"
   cheesex-node connect --name "my-linux-provider"
   ```

The agent enrolls once, saves its individual provider token in `~/.config/CheeseX/provider.json` with owner-only permissions, and sends a heartbeat every 30 seconds. On later starts, the saved provider credentials are reused; the bootstrap secret is no longer needed. Use `--interval 45s` to change the heartbeat interval or `--config /path/to/provider.json` to select a separate credentials file.

The provider token grants access to that provider's heartbeat endpoint. The separate `SCHEDULER_TOKEN` is an operator credential for creating, inspecting and releasing reservations; never put it in provider configuration or public client apps. Do not share the config file or commit it to Git. Stop the agent with Ctrl+C. The agent reports CPU and memory capacity only; it does not yet receive or execute cloud workloads.

## Public Control Plane

- Dashboard: https://cheesex-control-plane.cristopheriguaran-7.workers.dev/
- API base: https://cheesex-control-plane.cristopheriguaran-7.workers.dev
- Persistent provider registry: Cloudflare D1 (`cheesex-control-plane`).
- Worker source and schema: `cloudflare/worker/`.
- `GET /health`
- `GET /v1/node/capacity`
- `GET /v1/platform/services`
- `GET /v1/providers`
- `POST /v1/providers/enroll` — requires the enrollment bearer token; returns a provider token once.
- `POST /v1/providers/{id}/heartbeat` — requires that provider's bearer token.
- `POST /v1/scheduler/plan` — placement preview using unreserved capacity.
- `POST /v1/scheduler/reservations` — creates a time-limited capacity reservation; requires `SCHEDULER_TOKEN`.
- `GET /v1/scheduler/reservations?limit=100` — lists recent reservations (maximum 250); requires `SCHEDULER_TOKEN`.
- `GET /v1/scheduler/reservations/{id}` — inspects a reservation; requires `SCHEDULER_TOKEN`.
- `DELETE /v1/scheduler/reservations/{id}` — releases an active reservation; requires `SCHEDULER_TOKEN`.

Example enrollment request:

```sh
curl -X POST http://127.0.0.1:9780/v1/providers/enroll \
  -H "Authorization: Bearer $CHEESEX_ENROLLMENT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"provider-one","cpu_total":8,"cpu_available":6,"memory_total_mb":16384,"memory_available_mb":8192}'
```

Save the returned `provider_token` securely. It is not shown again.

## Security boundaries

- The node administration API binds to loopback only. The optional `--hosting-listen` listener exposes published static files only; it does not expose Docker, provider management or administrative endpoints.
- The public Cloudflare Worker exposes health, service catalog and provider-list endpoints over HTTPS. Scheduler reservation operations are separately protected by the `SCHEDULER_TOKEN` secret.
- Public provider enrollment remains disabled until the operator configures the `ENROLLMENT_TOKEN` Worker secret.
- Provider heartbeats require individual bearer tokens; only SHA-256 token hashes are stored in D1.
- Each enrolled provider receives an individual random token; only its SHA-256 hash is persisted.
- Registry files are created with owner-only directory permissions where supported.
- The local Docker runtime only manages workloads carrying CheeseX ownership labels; it does not expose a general-purpose host shell. Public remote workload dispatch is not enabled yet.
- Static Hosting validates site/version/path segments and requires `CHEESEX_STORAGE_TOKEN` for write/publish operations. Garage S3 credentials remain on the provider node and are never sent to browsers.
- Before workload deployment is enabled, CheeseX still needs user identity, fine-grained authorization, quotas, audit logs, and stronger workload isolation. The current public API does not execute workloads or remote commands.

## License

MIT (see [LICENSE](LICENSE)).


## CheeseX Storage and Hosting (Garage)

CheeseX uses Garage as its object-storage engine. Garage is an open-source, self-hosted, geo-distributed object store with an S3-compatible API. CheeseX connects to Garage using S3 Signature Version 4; the Go node uses the Apache-2.0 MinIO Go SDK as an S3 client. Garage itself is AGPL-3.0, so review its license obligations when offering modified versions as a network service.

### Local development Garage

The repository includes a pinned Garage 2.6.0 development deployment. It is deliberately single-node with replication factor 1: it has persistent Docker volumes, but it does not provide redundancy and must not be treated as a production cluster.

Create a private environment file and generate a different value for each secret:

`sh
cd deploy/garage
cp .env.example .env
openssl rand -hex 32   # GARAGE_RPC_SECRET
openssl rand -hex 32   # GARAGE_ADMIN_TOKEN
openssl rand -hex 32   # GARAGE_METRICS_TOKEN
printf 'GK%s\n' "$(openssl rand -hex 16)"  # CHEESEX_GARAGE_ACCESS_KEY
openssl rand -hex 32   # CHEESEX_GARAGE_SECRET_KEY
openssl rand -hex 32   # CHEESEX_STORAGE_TOKEN
`

Paste each generated value into the corresponding field in .env. Keep .env private and never commit it.

Start Garage:

`sh
docker compose up -d
`

Load the same settings into the CheeseX Node process:

`sh
set -a
. ./.env
set +a
cheesex-node serve --listen 127.0.0.1:9780 --hosting-listen 127.0.0.1:9781
`

The S3 endpoint is published only on 127.0.0.1:3900 by the sample Compose file. Garage's admin API and RPC port are not published to the host.

### Garage settings used by CheeseX

The CheeseX Node reads these environment variables:

| Variable | Purpose |
|---|---|
| CHEESEX_GARAGE_ENDPOINT | Garage S3 URL, such as http://127.0.0.1:3900 or an HTTPS endpoint |
| CHEESEX_GARAGE_ACCESS_KEY | S3 access-key ID created by Garage |
| CHEESEX_GARAGE_SECRET_KEY | Corresponding S3 secret key |
| CHEESEX_GARAGE_BUCKET | Existing bucket used by CheeseX (development default: cheesex-storage) |
| CHEESEX_GARAGE_REGION | S3 region; Garage's configured region is garage |
| CHEESEX_STORAGE_MAX_FILE_BYTES | Optional per-file limit in bytes; defaults to 10 MiB |
| CHEESEX_STORAGE_TOKEN | Separate bearer token protecting the node's upload and publish API |

The S3 key and secret are used server-side by CheeseX Node only. They are not returned by the Control Plane and must never be embedded in a browser application. CHEESEX_STORAGE_TOKEN is a separate credential for callers that upload or publish files through the node API.

The configured bucket must exist and the S3 key must have read/write access to it. The local Garage sample creates the access key and bucket on first boot using Garage's --default-bucket option. Existing deployments should create a dedicated bucket and a dedicated access key for CheeseX, then grant that key access only to that bucket.

For a production provider, create a separate bucket and access key for that provider. Garage's official CLI supports this workflow:

```sh
garage bucket create cheesex-node-a
garage key create cheesex-node-a
garage bucket allow --read --write cheesex-node-a --key cheesex-node-a
garage key info cheesex-node-a
```

Copy that key's ID and secret into only that provider's `CHEESEX_GARAGE_ACCESS_KEY` and `CHEESEX_GARAGE_SECRET_KEY`; set `CHEESEX_GARAGE_BUCKET=cheesex-node-a`. Repeat with a different bucket and key for every provider. Do not reuse the cluster's default development key across provider machines. The node key needs read and write access to its bucket, but does not need bucket-owner permissions. This limits the impact of a leaked provider credential to that provider's bucket.

### Object layout and publishing

CheeseX stores static assets in Garage object keys using this layout:

`text
sites/<site>/<version>/<relative-file-path>
sites/<site>/.cheesex/active-version
`

Uploading a new version does not replace the live version. Publishing first verifies that the version contains index.html, then writes the active-version marker in Garage. The node serves only the selected version through its read-only Hosting listener. CheeseX versions are implemented with object-key prefixes; they do not depend on Garage bucket-versioning support.

Upload and publish through the provider's loopback administration API (or a secure SSH port-forward):

`sh
mkdir -p site
printf '<h1>Hello from CheeseX</h1>' > site/index.html

curl --fail-with-body -X PUT \
  -H "Authorization: Bearer $CHEESEX_STORAGE_TOKEN" \
  -H "Content-Type: text/html" \
  --upload-file site/index.html \
  http://127.0.0.1:9780/v1/storage/sites/my-site/versions/v1/index.html

curl --fail-with-body -X POST \
  -H "Authorization: Bearer $CHEESEX_STORAGE_TOKEN" \
  http://127.0.0.1:9780/v1/storage/sites/my-site/versions/v1/publish

curl http://127.0.0.1:9781/sites/my-site/
`

Upload all files under a new version name (for example v2) before publishing it. Old versions remain in Garage until a future retention/cleanup policy removes them.

### Production Garage clusters

The Compose profile above is for local development only. For production, follow Garage's official multi-node deployment guide: https://garagehq.deuxfleurs.fr/documentation/cookbook/real-world/

Use a consistent replication factor on every node and a factor of 3 only when at least three storage nodes can be placed in separate failure zones. All members must share the same RPC secret and have routable RPC addresses; do not expose the admin API publicly. Keep the S3 API behind HTTPS and restrict the Garage RPC port to cluster members.

A one-node Garage installation has no redundancy. Replication also consumes physical capacity: with three replicas, usable storage is lower than the sum of all provider disks. Providers must contribute persistent storage and reliable network connectivity; an offline provider cannot serve its own public listener, even though Garage can continue operating when its configured replica/zone availability allows it.

For Garage's full feature set, limitations and S3 API compatibility, see https://garagehq.deuxfleurs.fr/documentation/.

### Public Hosting access

The node's administration API remains on 127.0.0.1:9780. The optional listener on 127.0.0.1:9781 serves only published static files. To make a site public, expose only that static listener through an HTTPS reverse proxy or an outbound tunnel. Do not proxy the administration API or Garage's admin/RPC endpoints to the Internet.

The public URL for this first implementation is https://sites.example.com/sites/my-site/. The Control Plane does not yet select a storage cluster for a project or route traffic automatically between provider clusters.

### Docker application hosting

The Control Plane can validate a Docker image request and enqueue a provider job through POST /v1/hosting/sites/<site-id>/deployments with {"kind":"docker","image":"nginx:stable","cpu_cores":1,"memory_mb":512,"container_port":80}. The current cheesex-node connect agent still only enrolls and sends heartbeats; it does not yet claim or execute Hosting jobs. A queued Docker deployment is not a running application.
