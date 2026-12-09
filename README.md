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
- Provider-local versioned static-site storage with authenticated uploads, atomic publishing, path traversal protection and a separate read-only public file listener.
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

The administration API listens on `127.0.0.1:9780` by default. Registry data is stored in the user's configuration directory under `CheeseX/registry.json`. Set `CHEESEX_STATE_DIR` to choose another state directory. Static files are stored under `CheeseX/storage`; set `CHEESEX_STORAGE_DIR` to choose another disk or mount point. Set `CHEESEX_STORAGE_TOKEN` to a long random value before using the storage upload and publish endpoints. The default maximum static file size is 10 MiB.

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
- Static hosting writes only beneath the configured CheeseX storage root, rejects path traversal and escaping symlinks, and requires `CHEESEX_STORAGE_TOKEN` for write/publish operations.
- Before workload deployment is enabled, CheeseX still needs user identity, fine-grained authorization, quotas, audit logs, and stronger workload isolation. The current public API does not execute workloads or remote commands.

## License

MIT (see [LICENSE](LICENSE)).


## CheeseX Hosting and provider-local storage

Static site files are stored on the provider's own disk. The Control Plane does not store site assets and has no R2 binding. A provider can publish multiple versions and atomically switch the active version without uploading to a paid object-storage service.

### Start a provider node

Configure a private storage token and start both the local administration API and the isolated static-file listener:

```sh
export CHEESEX_STORAGE_TOKEN="$(openssl rand -hex 32)"
cheesex-node serve --listen 127.0.0.1:9780 --hosting-listen 127.0.0.1:9781
```

Keep `CHEESEX_STORAGE_TOKEN` private. The administration API remains on loopback at port 9780. The optional hosting listener at port 9781 serves only published static files and accepts only GET/HEAD requests. Do not expose port 9780 to the public Internet.

Storage defaults to `~/.config/CheeseX/storage` on Linux. Set `CHEESEX_STORAGE_DIR` before starting the node to place the data on another disk or mounted volume. The default per-file upload limit is 10 MiB and the default total storage quota is 10 GiB per node. Set `CHEESEX_STORAGE_MAX_BYTES` to a positive byte count before startup to change the node quota.

### Upload and publish a static site

The examples below run on the provider machine or through a secure SSH port-forward to its loopback administration API. Replace the sample site slug and file paths with your own values.

```sh
mkdir -p site
printf '<h1>Hello from CheeseX</h1>' > site/index.html

curl --fail-with-body -X PUT \
  -H "Authorization: Bearer $CHEESEX_STORAGE_TOKEN" \
  --upload-file site/index.html \
  http://127.0.0.1:9780/v1/storage/sites/my-site/versions/v1/index.html

curl --fail-with-body -X POST \
  -H "Authorization: Bearer $CHEESEX_STORAGE_TOKEN" \
  http://127.0.0.1:9780/v1/storage/sites/my-site/versions/v1/publish
```

The published site is served by the isolated listener:

```sh
curl http://127.0.0.1:9781/sites/my-site/
```

Upload a complete new version under a new version name (for example `v2`) and publish it only after all files, including `index.html`, have been uploaded. Publishing switches the active version atomically; previous versions remain on the provider disk.

### Make a site reachable from the Internet

To serve a site publicly, the provider must make the static-only listener reachable through an HTTPS reverse proxy or an equivalent secure tunnel. For example, Caddy can proxy a hostname to the loopback listener:

```caddyfile
sites.example.com {
    reverse_proxy 127.0.0.1:9781
}
```

The path for this first implementation is `https://sites.example.com/sites/my-site/`. The reverse proxy must terminate HTTPS. Do not proxy the administration API on port 9780.

Providers behind CGNAT or restrictive firewalls need an outbound tunnel or another public reverse proxy. CheeseX's Control Plane does not tunnel traffic to offline or unreachable providers. If the provider goes offline, its sites are unavailable until it returns. Custom-domain routing and automatic provider selection are not implemented yet.

### Cloudflare Control Plane

The Worker remains responsible for provider enrollment, the service catalog, scheduling metadata and Hosting metadata. Deploy it without creating or binding an R2 bucket:

```sh
cd cloudflare/worker
npx wrangler d1 migrations apply cheesex-control-plane --remote
npx wrangler secret put HOSTING_TOKEN
npx wrangler deploy
```

The Worker still requires the existing `ENROLLMENT_TOKEN` and `SCHEDULER_TOKEN` secrets for their respective APIs. `HOSTING_TOKEN` protects the control-plane Hosting metadata and Docker-job endpoints; it is not the local provider storage token. Static site upload and publish operations go directly to the provider node's local storage API, not to the Worker. The operator currently chooses the provider endpoint manually; automatic provider selection is not implemented.

The old Worker `/sites/<slug>/` asset-serving route now returns HTTP 410 to make the storage migration explicit. Existing R2-hosted content is not migrated automatically.

### Docker application deployments

The Control Plane can validate a Docker image request and enqueue a provider job through `POST /v1/hosting/sites/<site-id>/deployments` with `{"kind":"docker","image":"nginx:stable","cpu_cores":1,"memory_mb":512,"container_port":80}`. However, the current `cheesex-node connect` agent still only enrolls and sends heartbeats; it does not yet claim or execute Hosting jobs. A queued Docker deployment is therefore not a running application.

