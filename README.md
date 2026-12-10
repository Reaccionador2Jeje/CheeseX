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

## CXVI Virtual Infrastructure

CXVI provides logical Shared and Dedicated Towers with CPU and memory quotas. Its Go domain model and PostgreSQL persistence adapter are implemented in `internal/virtual`; the Neon schema migration is `migrations/cxvi/0001_core.sql`.

The local Go API exposes authenticated tower endpoints when `DATABASE_URL` and `CHEESEX_CXVI_TOKEN` are configured:

- `POST /v1/towers`
- `GET /v1/towers`
- `GET /v1/towers/{id}`
- `POST /v1/towers/{id}/allocations`

See [CXVI persistence and API](docs/cxvi/PERSISTENCE.md) for configuration and request formats. Allocation writes lock the tower row in PostgreSQL before checking capacity, preventing concurrent over-allocation. The API fails closed when its token or database is unavailable.

**Current boundary:** these endpoints are part of the Go node's loopback-only administration API. They are not yet wired into the public Cloudflare Worker Control Plane, and tower allocations are logical quotas rather than remote workload deployments. Provider placement and workload execution remain future integrations.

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

### Windows

Install Node.js 20+ (64-bit), open PowerShell, then:

```powershell
npm install --global cheesex-cli
cheesex --version
cheesex-node version
cheesex-node doctor
$env:CHEESEX_ENROLLMENT_TOKEN = "YOUR_BOOTSTRAP_SECRET"
cheesex-node connect --name "my-windows-provider"
```

The NPM installer automatically selects `cheesex-node-windows-amd64.exe` on x64 Windows or `cheesex-node-windows-arm64.exe` on ARM64 Windows and verifies its SHA-256 checksum. Keep the PowerShell window open while the provider agent is running.

### macOS

Install Node.js 20+ (Homebrew or the official Node.js installer), open Terminal, then:

```sh
npm install --global cheesex-cli
cheesex --version
cheesex-node version
cheesex-node doctor
export CHEESEX_ENROLLMENT_TOKEN="YOUR_BOOTSTRAP_SECRET"
cheesex-node connect --name "my-macos-provider"
```

The NPM installer selects the native Intel (`darwin-amd64`) or Apple Silicon (`darwin-arm64`) binary automatically and verifies its SHA-256 checksum. On first launch, macOS may ask for confirmation to run a downloaded executable; only install the official package and release from this repository.

**Android with Ubuntu `proot-distro`:** when you run Node.js inside the Ubuntu environment, it normally reports `linux/arm64`, so CheeseX selects the Linux ARM64 binary—not the Android/Termux binary. This is intentional: the Ubuntu userspace needs the Linux build. The Android/Termux binary is selected only when the CLI runs directly in Termux. The Android kernel and proot limitations still apply; this does not provide Docker or full systemd support inside proot.

The package's `postinstall` hook automatically downloads the matching native executable from the GitHub Release and verifies its SHA-256 checksum. No Go toolchain, repository clone, ZIP download, manual extraction or local compilation is required. The NPM publication workflow creates the matching GitHub Release first and publishes the NPM package only after all native binaries and checksum files are available.

For Ubuntu running inside Termux `proot-distro`, run the install command from inside Ubuntu. Node reports `linux/arm64` there, so the installer selects the Linux ARM64 executable. If you run Node directly in Termux, it selects the Android ARM64 executable.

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

The NPM CLI and its native binaries are released together. For version 0.1.7, after the release-preparation commit passes CI on `main`, create and push the matching CLI tag:

```sh
git checkout main
git pull --ff-only
git tag cli-v0.1.7
git push origin cli-v0.1.7
```

The `Publish CheeseX Node and NPM CLI` workflow checks that the tag matches `package.json`, builds all supported native targets, publishes GitHub Release `v0.1.6` with SHA-256 files, and only then publishes `cheesex-cli@0.1.7` to NPM using Trusted Publishing. **Do not publish the NPM package separately**; that would recreate a package whose native download does not exist. The `cheesex-node` launcher also attempts a checksum-verified repair if its local executable is missing.

### Standalone installers (Windows and macOS)

If you do not want to install Node.js or NPM, download the native provider installer from the [GitHub Releases](https://github.com/Reaccionador2Jeje/CheeseX/releases) page:

| Platform | Installer |
|---|---|
| Windows x64 | `CheeseX-Node-<version>-windows-amd64.msi` |
| Windows ARM64 | `CheeseX-Node-<version>-windows-arm64.msi` |
| macOS Intel | `CheeseX-Node-<version>-macos-intel.pkg` |
| macOS Apple Silicon | `CheeseX-Node-<version>-macos-apple-silicon.pkg` |

Replace `<version>` with the release version shown on GitHub Releases. Each installer has a matching `.sha256` checksum file.

**Windows:** run the MSI matching your processor architecture. It installs `cheesex-node.exe` in `C:\\Program Files\\CheeseX\\` and adds that directory to the system PATH. Open a new PowerShell window after installation:

```powershell
cheesex-node version
cheesex-node doctor
$env:CHEESEX_ENROLLMENT_TOKEN = "YOUR_BOOTSTRAP_SECRET"
cheesex-node connect --name "my-windows-provider"
```

**macOS:** choose Intel or Apple Silicon to match your Mac, open the PKG installer, and follow the installer steps. It installs `cheesex-node` in `/usr/local/bin`:

```sh
cheesex-node version
cheesex-node doctor
export CHEESEX_ENROLLMENT_TOKEN="YOUR_BOOTSTRAP_SECRET"
cheesex-node connect --name "my-macos-provider"
```

These standalone installers install the native **provider node** only. The JavaScript `cheesex` management CLI remains distributed through NPM and requires Node.js. The first MSI/PKG builds are not code-signed or notarized; Windows SmartScreen or macOS Gatekeeper may show an origin warning. Verify the SHA-256 checksum against the matching release file before installing. Do not install binaries from unofficial sources.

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

Storage Pool routes are provided by migration 0005. Apply the migration and deploy the Worker version containing these routes before using the API. This code change does not apply the migration to the live Cloudflare database:

~~~sh
cd cloudflare/worker
npx wrangler d1 migrations apply cheesex-control-plane --remote
npx wrangler deploy
~~~

Configure two Worker secrets. \`STORAGE_TOKEN\` authorizes Storage operator actions. \`STORAGE_ENCRYPTION_KEY\` is a 32-byte random hex key used to encrypt the Garage RPC secret and each member's S3 key/secret at rest in D1:

~~~sh
openssl rand -hex 32
npx wrangler secret put STORAGE_TOKEN
npx wrangler secret put STORAGE_ENCRYPTION_KEY
~~~

Save a secure offline backup of \`STORAGE_ENCRYPTION_KEY\`. Losing it means the Worker cannot decrypt the existing pool RPC secret or provider S3 credentials. Do not put either secret in the dashboard, browser code, repository or provider command-line arguments.

### Manage Storage Pools from the CheeseX CLI

The NPM CLI includes operator commands for pool creation, one-time invitations, layout review/confirmation and per-provider S3 credential provisioning. The Worker secret remains named `STORAGE_TOKEN`; the local CLI reads it from `CHEESEX_STORAGE_TOKEN`. Never pass secrets as command-line arguments.

~~~sh
export CHEESEX_API_URL="https://cheesex-control-plane.cristopheriguaran-7.workers.dev"
export CHEESEX_STORAGE_TOKEN="YOUR_STORAGE_OPERATOR_TOKEN"
export CHEESEX_STORAGE_RPC_SECRET="$(openssl rand -hex 32)"

cheesex storage pools create \
  --name shared-storage \
  --replication 3 \
  --s3-endpoint https://s3.example.net \
  --bucket cheesex-shared \
  --region garage

cheesex storage pools list
unset CHEESEX_STORAGE_RPC_SECRET
~~~

The Worker encrypts the RPC secret when the pool is created; the local environment variable can be unset immediately. Providers receive the secret only through their own one-time authenticated invitation. For every provider, create a one-time invitation:

~~~sh
cheesex storage invites create \
  --pool POOL_ID \
  --provider PROVIDER_UUID \
  --zone zone-a \
  --rpc-address 100.64.0.10:3901 \
  --capacity 500000000000 \
  --expires 60
~~~

Deliver the returned invitation code privately to the matching provider. Once all expected nodes have registered and sent fresh heartbeats, review the plan and confirm only after manually applying the listed Garage commands:

~~~sh
cheesex storage layout show --pool POOL_ID
# Run and inspect the Garage layout commands from the plan.
cheesex storage layout applied --pool POOL_ID --version 1
~~~

Use the exact next version returned by the layout plan. The confirmation command records an already-applied Garage layout; it does not execute Garage commands.

A Garage Storage Pool is a **trust domain**. All members share its Garage RPC secret and S3 bucket. Each provider receives a distinct S3 key so it can be rotated or revoked independently, but each key has read/write access to the shared bucket. Consequently, every member can read and write all objects in that pool. Invite only provider operators who are trusted with the complete pool contents. Use separate pools for separate trust groups; do not mix unknown or untrusted machines in one pool.

### Create the pool

Choose a public HTTPS endpoint that will front the Garage S3 API, a valid lowercase bucket name, and a random RPC secret. The bucket and per-provider S3 keys are created **after** the Garage layout is active, not during invitations.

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

The response contains the pool ID but never returns the RPC secret. Keep the pool ID. The same pool RPC secret is encrypted in D1 and delivered only through one-time invitations.

### Invite and start the first Garage node

Enroll the first Linux provider with the normal CheeseX provider process and obtain its provider ID from \`GET /v1/providers\`. Choose a private mesh RPC address reachable by every future Garage member on TCP port 3901. The zone name must identify an independent failure domain (for example, a different datacenter or site, not merely another computer in the same room). For a three-way replicated pool, plan three distinct zones before joining providers.

Create a one-time invitation for the first provider:

~~~sh
curl --fail-with-body -sS -X POST "$CHEESEX_API_URL/v1/storage/pools/POOL_ID/invites" \
  -H "Authorization: Bearer $STORAGE_TOKEN" \
  -H "Content-Type: application/json" \
  -d "$(jq -n \
    --arg provider "PROVIDER_UUID" \
    --arg zone "zone-a" \
    --arg rpc "100.64.0.10:3901" \
    --argjson capacity 500000000000 \
    '{provider_id:$provider,zone:$zone,rpc_address:$rpc,capacity_bytes:$capacity}')"
~~~

Deliver the returned \`invitation_code\` privately to that provider. It is a one-time 64-character code and expires.

On the provider, accept the invitation and generate private Garage configuration files:

~~~sh
cheesex-node storage join --invitation "ONE_TIME_INVITATION_CODE"
cheesex-node storage config
cheesex-node storage env
~~~

The generated \`garage.toml\` and \`compose.env\` are saved under the user's CheeseX configuration directory with owner-only permissions. They contain the pool RPC secret and persistent host paths; keep them private. No S3 key is required yet.

Start Garage with the same Compose file on every pool member:

~~~sh
docker compose --env-file "$HOME/.config/CheeseX/garage/compose.env" \
  -f deploy/garage/provider-compose.yaml up -d
~~~

The provider uses host networking so Garage members can contact one another directly on port 3901. The RPC port must be reachable only inside the trusted private mesh; do not publish it openly to the Internet. The S3 endpoint must be HTTPS and front a reachable Garage S3 API. Keep the Garage admin endpoint private.

Register the actual Garage node ID. The command prints a full identifier; pass the 64-character hex ID before the \`@\` address:

~~~sh
docker exec cheesex-garage /garage node id
cheesex-node storage register --garage-node-id "FULL_64_CHARACTER_NODE_ID"
~~~

Keep the normal \`cheesex-node connect\` agent running. It sends the provider heartbeat and, after Garage registration, the Storage heartbeat. If the agent was already running before the Storage invitation was accepted, restart it so it loads the saved Storage membership.

### Add the other Garage members

Invite providers one at a time. Each must be an enrolled Linux provider with its own private mesh RPC address, unique failure zone and contributed disk capacity. For every additional provider:

1. Create an invitation using \`POST /v1/storage/pools/POOL_ID/invites\` with its provider UUID, zone, RPC address and capacity.
2. On that provider run \`cheesex-node storage join --invitation "ONE_TIME_CODE"\`.
3. Run \`cheesex-node storage config\` and \`cheesex-node storage env\`.
4. Start \`deploy/garage/provider-compose.yaml\` with its private \`compose.env\`.
5. Run \`docker exec cheesex-garage /garage node id\` and register its 64-character ID with \`cheesex-node storage register --garage-node-id ...\`.

The invite response includes the already registered Garage peers as \`bootstrap_peers\`; the generated TOML includes those peers so the new daemon can contact the existing cluster. Add nodes sequentially so each existing node has a registered ID before inviting the next one. Garage discovers additional peers transitively.

### Review and apply the Garage layout

A pool with replication factor 3 is ready only when it has at least three registered members in three different zones and every member has sent a fresh Storage heartbeat (within 90 seconds).

Ask the Control Plane for the layout plan:

~~~sh
curl --fail-with-body -sS "$CHEESEX_API_URL/v1/storage/pools/POOL_ID/layout" \
  -H "Authorization: Bearer $STORAGE_TOKEN"
~~~

When \`ready_to_apply\` is true, the response includes one \`garage layout assign\` command for every pending node, then \`garage layout show\` and \`garage layout apply --version N\`. Run the assignment commands on a Garage node. Carefully inspect the output from \`garage layout show\`: confirm every intended node, zone, capacity and tag. Only then execute the returned \`garage layout apply --version N\` command **once**.

After Garage reports that the layout version was applied, confirm the exact version to CheeseX:

~~~sh
curl --fail-with-body -sS -X POST "$CHEESEX_API_URL/v1/storage/pools/POOL_ID/layout/applied" \
  -H "Authorization: Bearer $STORAGE_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"version":1}'
~~~

Use the exact version returned by the layout endpoint; do not copy the example version blindly. This endpoint records the operator's already-applied Garage layout and promotes pending D1 members. It does not execute Garage commands itself.

### Create the bucket and provision per-provider S3 keys

Only after the Garage layout is active, create the pool bucket and a separate S3 key for each member. Use the Garage CLI from a node with administrative access. For example, create the shared bucket and the first provider's key:

~~~sh
docker exec cheesex-garage /garage bucket create cheesex-shared
docker exec cheesex-garage /garage key create cheesex-node-a
docker exec cheesex-garage /garage bucket allow --read --write cheesex-shared --key cheesex-node-a
docker exec cheesex-garage /garage key info cheesex-node-a
~~~

Copy that key's access ID and secret privately. Store it for the matching active member from the operator machine. The values are read from environment variables and are never printed by the CLI:

~~~sh
export CHEESEX_STORAGE_S3_ACCESS_KEY="GARAGE_ACCESS_KEY_ID"
export CHEESEX_STORAGE_S3_SECRET_KEY="GARAGE_SECRET_KEY"
cheesex storage credentials set --pool POOL_ID --provider PROVIDER_UUID
unset CHEESEX_STORAGE_S3_ACCESS_KEY CHEESEX_STORAGE_S3_SECRET_KEY
~~~

The Worker encrypts the credentials using `STORAGE_ENCRYPTION_KEY`. The access ID and secret are not included in the API response. Repeat with a different Garage key for every active member. Do not share a provider's key with another provider. The lower-level HTTP endpoint remains available for automation that does not use the CLI.

Each provider then retrieves only its own credentials through its provider token:

~~~sh
cheesex-node storage sync
~~~

This saves the endpoint, bucket, region and that provider's S3 key/secret in its private \`provider.json\`. Restart \`cheesex-node serve\` after syncing so CheeseX loads the Garage S3 settings:

~~~sh
cheesex-node serve --listen 127.0.0.1:9780 --hosting-listen 127.0.0.1:9781
~~~

The provider's existing \`cheesex-node connect\` process continues sending Storage heartbeats. Static Hosting uploads and reads now go through the shared Garage bucket.

### Operational boundaries

- The operator must provision the private RPC mesh and HTTPS S3 reverse proxy.
- The operator creates Garage buckets and S3 keys; CheeseX encrypts key material in D1 but does not call Garage's admin API to mint keys.
- The operator reviews/applies Garage layouts manually. CheeseX produces the plan and records the confirmed version.
- Per-provider keys are distinct, but all members of one pool can read/write that entire pool bucket. Use separate pools for separate trust groups.
- Provider removal, automated Garage key revocation, disk replacement/rebalancing and recovery workflows remain future work.
- Public Hosting still requires a healthy provider listener or reverse proxy/tunnel. The Control Plane does not yet route public hostnames across provider nodes automatically.
- Docker Hosting jobs remain queued; provider agents do not yet claim or execute them.

For Garage's full feature set, limitations and S3 API compatibility, see https://garagehq.deuxfleurs.fr/documentation/.

### Public Hosting access

The node's administration API remains on 127.0.0.1:9780. The optional listener on 127.0.0.1:9781 serves only published static files. To make a site public, expose only that static listener through an HTTPS reverse proxy or an outbound tunnel. Do not proxy the administration API or Garage's admin/RPC endpoints to the Internet.

The public URL for this first implementation is https://sites.example.com/sites/my-site/. The Control Plane does not yet select a storage cluster for a project or route traffic automatically between provider clusters.

### Docker application hosting

The Control Plane can validate a Docker image request and enqueue a provider job through POST /v1/hosting/sites/<site-id>/deployments with {"kind":"docker","image":"nginx:stable","cpu_cores":1,"memory_mb":512,"container_port":80}. The current cheesex-node connect agent still only enrolls and sends heartbeats; it does not yet claim or execute Hosting jobs. A queued Docker deployment is not a running application.
