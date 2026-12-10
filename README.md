# CheeseX

**CheeseX** is an open-source distributed digital server infrastructure. Independent providers contribute capacity from computers they own and explicitly enroll, forming a shared network that users can consume as cloud services.

CheeseX is designed as a distributed cloud platform: compute, containers, storage, databases, hosting, private networking and multi-node clusters. Docker is one workload runtime. PC virtual machines and desktop-PC emulation are out of scope; those belong to the separate QORVEX project.

## Platform services

| Service | Purpose | Stage |
|---|---|---|
| CheeseX Containers | Docker-based container workloads | Foundation |
| CheeseX Compute | CPU and memory capacity allocation | Foundation |
| CheeseX Storage | Garage object storage pools with trusted providers and zone-aware replication. | Foundation |
| CheeseX Database | Managed database services | Planned |
| CheeseX Hosting | Static websites and Docker application hosting | First implementation |
| CheeseX Networks | Private connectivity between services | Planned |
| CheeseX Clusters | Multi-node distributed applications | Planned |

## Current implementation

- Go-based CheeseX Node for Linux, Windows, macOS and Android (Termux on ARM64).
- Garage-backed versioned static-site storage using its S3-compatible API, authenticated uploads, active-version metadata and a read-only public file listener.
- Opt-in Garage Storage Pools with one-time provider invitations, encrypted pool RPC secrets, per-provider S3 credentials, node identity registration and storage heartbeats.
- Zone-aware layout planning that requires the configured number of distinct online failure zones and leaves layout application to the operator.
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

The single-node Compose profile above is only for local development. It uses replication factor 1 and has no redundancy. A production Storage Pool is a Garage cluster where every member has the same replication factor, the same RPC secret and mutually reachable RPC addresses. Garage recommends three nodes in three distinct failure zones for three-way replication. Its official deployment guide is https://garagehq.deuxfleurs.fr/documentation/cookbook/real-world/.

A Garage pool is a **trust domain**. Every member shares the cluster RPC secret and every CheeseX member key is granted read/write access to the pool's shared S3 bucket. The keys are different so they can be rotated or revoked independently, but they do not isolate one provider's objects from the other members. Only invite providers whose operators are trusted with all data in that pool. Use a separate pool for a separate trust group. Do not admit arbitrary, unknown or untrusted computers into one pool.

Garage nodes must be able to reach each other on TCP port 3901 using a stable private address. Use a private overlay such as WireGuard, Nebula or another operator-managed mesh when providers are behind NAT/CGNAT. The address given to an invitation becomes that node's rpc_public_addr. Keep port 3901 reachable only within the trusted pool network. The S3 public endpoint must be HTTPS and should use a reverse proxy that forwards to a healthy Garage S3 listener. Garage's admin endpoint must remain private.

Replication consumes physical capacity: three replicas use more disk than one copy, and available capacity is constrained by the cluster layout. Every provider contributes its own persistent metadata and object-data directories. Never point the Garage volumes at temporary directories.

### Creating a CheeseX Storage Pool

The following endpoints are added by the Storage Pools migration. Apply migration 0005 and deploy the Worker version containing these routes before using the API. They are not applied to the live Cloudflare database by this code change:

~~~sh
cd cloudflare/worker
npx wrangler d1 migrations apply cheesex-control-plane --remote
npx wrangler deploy
~~~

Configure two Worker secrets. STORAGE_TOKEN authorizes Storage operator actions. STORAGE_ENCRYPTION_KEY is a 32-byte random hex key used to encrypt the Garage RPC secret and invitation S3 credentials at rest in D1:

~~~sh
openssl rand -hex 32
npx wrangler secret put STORAGE_TOKEN
npx wrangler secret put STORAGE_ENCRYPTION_KEY
~~~

Save a secure offline backup of STORAGE_ENCRYPTION_KEY. Losing it means the Worker cannot decrypt existing pool secrets or pending invitation credentials. Do not put either secret in the dashboard, browser code, repository, or provider command-line arguments.

Create a pool. The S3 endpoint is the public HTTPS URL that will front the Garage S3 API. The bucket name is chosen now and is created by Garage during the first-node bootstrap. The RPC secret is generated once and is distributed only through provider invitations:

~~~sh
export CHEESEX_API_URL="https://cheesex-control-plane.cristopheriguaran-7.workers.dev"
export STORAGE_TOKEN="YOUR_STORAGE_OPERATOR_TOKEN"
rpc_secret="$(openssl rand -hex 32)"

payload="$(jq -n \
  --arg name "shared-storage" \
  --arg endpoint "https://s3.example.net" \
  --arg bucket "cheesex-shared" \
  --arg rpc "$rpc_secret" \
  '{name:$name,replication_factor:3,s3_endpoint:$endpoint,s3_bucket:$bucket,s3_region:"garage",rpc_secret:$rpc}')"

curl --fail-with-body -sS -X POST "$CHEESEX_API_URL/v1/storage/pools" \
  -H "Authorization: Bearer $STORAGE_TOKEN" \
  -H "Content-Type: application/json" \
  -d "$payload"
unset rpc_secret payload
~~~

The response contains the pool ID but never returns the RPC secret. Store the pool ID from the response.

### Inviting the first provider (bootstrap node)

Enroll the first Linux provider with the normal CheeseX provider process, then obtain its provider ID from GET /v1/providers. Choose a private mesh RPC address reachable by all Garage members and a zone name that identifies a real independent failure domain (for example, a different site or datacenter, not merely a different computer in the same room).

Generate the first S3 access key and secret. Keep these values private; the first Garage node will use them to create the initial bucket/key:

~~~sh
bootstrap_access_key="GK$(openssl rand -hex 16)"
bootstrap_secret_key="$(openssl rand -hex 32)"
~~~

Create a one-time invitation. The response includes invitation_code; deliver that code privately to the invited provider. The access/secret values supplied here must be the same values used for the initial Garage bucket/key:

~~~sh
curl --fail-with-body -sS -X POST "$CHEESEX_API_URL/v1/storage/pools/POOL_ID/invites" \
  -H "Authorization: Bearer $STORAGE_TOKEN" \
  -H "Content-Type: application/json" \
  -d "$(jq -n \
    --arg provider "PROVIDER_UUID" \
    --arg zone "zone-a" \
    --arg rpc "100.64.0.10:3901" \
    --arg key "$bootstrap_access_key" \
    --arg secret "$bootstrap_secret_key" \
    --argjson capacity 500000000000 \
    '{provider_id:$provider,zone:$zone,rpc_address:$rpc,capacity_bytes:$capacity,s3_access_key:$key,s3_secret_key:$secret}')"
~~~

On the provider, accept the invitation and generate the private Garage files:

~~~sh
cheesex-node storage join --invitation "ONE_TIME_INVITATION_CODE"
cheesex-node storage config
cheesex-node storage env --bootstrap
~~~

The generated garage.toml and compose.env are written under the user's CheeseX configuration directory with owner-only permissions. The bootstrap compose.env includes the first node's default S3 key and secret. Keep both files private.

Create persistent directories, then start only the first node with the bootstrap Compose file:

~~~sh
docker compose --env-file "$HOME/.config/CheeseX/garage/compose.env" \
  -f deploy/garage/bootstrap-compose.yaml up -d
~~~

The bootstrap profile starts Garage with the pool's shared RPC secret and creates the initial S3 bucket/key using the invitation credentials. It is for the first pool member only. Do not use it on later nodes.

Register the actual node identity shown by Garage:

~~~sh
docker exec cheesex-garage /garage node id
cheesex-node storage register --garage-node-id "FULL_64_CHARACTER_GARAGE_NODE_ID"
~~~

Keep the provider agent running. If cheesex-node connect was already running before the invitation was accepted, restart it so it loads the saved Storage membership and begins sending Storage heartbeats.

### Inviting additional providers

For each additional enrolled Linux provider, create a distinct Garage key on an existing Garage node, then grant that key access to the shared bucket:

~~~sh
garage key create cheesex-node-b
garage bucket allow --read --write cheesex-shared --key cheesex-node-b
garage key info cheesex-node-b
~~~

Copy that new key ID and secret into the next invitation request. Use the next provider UUID, a different zone, its reachable mesh RPC address and its contributed capacity. Never reuse the bootstrap/default key on all machines.

On the additional provider:

~~~sh
cheesex-node storage join --invitation "ONE_TIME_INVITATION_CODE"
cheesex-node storage config
cheesex-node storage env
docker compose --env-file "$HOME/.config/CheeseX/garage/compose.env" \
  -f deploy/garage/provider-compose.yaml up -d
docker exec cheesex-garage /garage node id
cheesex-node storage register --garage-node-id "FULL_64_CHARACTER_GARAGE_NODE_ID"
~~~

The invitation is single-use and expires. If it is lost or consumed before the provider finishes joining, create a fresh invitation. The node ID is stored in its persistent metadata directory; do not discard that directory after registration.

### Reviewing and applying the Garage layout

A pool with replication factor 3 is not ready until it has at least three registered members in three different zones and every registered member is sending a fresh Storage heartbeat. The Control Plane considers a member online when its last heartbeat is no older than 90 seconds.

Ask the Control Plane for the layout plan:

~~~sh
curl --fail-with-body -sS "$CHEESEX_API_URL/v1/storage/pools/POOL_ID/layout" \
  -H "Authorization: Bearer $STORAGE_TOKEN"
~~~

When ready_to_apply is true, the response includes the exact garage layout assign commands for every pending node, then garage layout show and garage layout apply --version N. Run the assign commands on a Garage node, review the complete output from garage layout show, confirm that every intended node is in the expected zone with the expected capacity, and only then execute the returned apply command **once**.

After Garage reports the new layout version as applied, confirm that version to CheeseX:

~~~sh
curl --fail-with-body -sS -X POST "$CHEESEX_API_URL/v1/storage/pools/POOL_ID/layout/applied" \
  -H "Authorization: Bearer $STORAGE_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"version":1}'
~~~

Use the exact version returned by the layout endpoint; do not copy the example version blindly. The confirmation endpoint records the operator's already-applied layout version and promotes pending members in D1. It does not run Garage commands itself and will refuse a version that is not the next version or a pool that is not ready.

For a local experiment, replication factor 1 is allowed, but it provides no redundancy and is not suitable for production. For a production replicated pool, use factor 3 and at least three independent zones. If the pool changes membership later, request a fresh layout, review it, apply it manually, and confirm the next version.

### What this implementation does not automate yet

- The operator must provision the Garage S3 HTTPS reverse proxy and the private RPC mesh.
- The operator creates the bucket and per-provider Garage keys; CheeseX stores invitation credentials encrypted but does not call Garage's admin API to mint them.
- The operator reviews and applies Garage layouts manually; CheeseX records the confirmed version.
- Provider removal, key revocation orchestration, disk replacement/rebalancing workflows and automated recovery are future work.
- Public Hosting still requires a healthy provider listener or a separate reverse proxy/tunnel. The Control Plane does not yet route a public hostname across storage providers automatically.
- Docker Hosting jobs remain queued; provider agents do not yet claim or execute them.

For Garage's full feature set, limitations and S3 API compatibility, see https://garagehq.deuxfleurs.fr/documentation/.

### Public Hosting access

The node's administration API remains on 127.0.0.1:9780. The optional listener on 127.0.0.1:9781 serves only published static files. To make a site public, expose only that static listener through an HTTPS reverse proxy or an outbound tunnel. Do not proxy the administration API or Garage's admin/RPC endpoints to the Internet.

The public URL for this first implementation is https://sites.example.com/sites/my-site/. The Control Plane does not yet select a storage cluster for a project or route traffic automatically between provider clusters.

### Docker application hosting

The Control Plane can validate a Docker image request and enqueue a provider job through POST /v1/hosting/sites/<site-id>/deployments with {"kind":"docker","image":"nginx:stable","cpu_cores":1,"memory_mb":512,"container_port":80}. The current cheesex-node connect agent still only enrolls and sends heartbeats; it does not yet claim or execute Hosting jobs. A queued Docker deployment is not a running application.
