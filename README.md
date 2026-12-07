# CheeseX

**CheeseX** is an open-source distributed digital server infrastructure. Independent providers contribute capacity from computers they own and explicitly enroll, forming a shared network that users can consume as cloud services.

CheeseX is more than a Docker runner: it is designed as a distributed cloud platform with compute, containers, storage, databases, hosting, private networking and multi-node clusters. Docker is one workload runtime. PC virtual machines and desktop-PC emulation are out of scope; those belong to the separate QORVEX project.

## Platform services

| Service | Purpose | Current stage |
|---|---|---|
| CheeseX Containers | Docker-based container workloads | Foundation |
| CheeseX Compute | CPU and memory capacity allocation | Foundation |
| CheeseX Storage | Distributed persistent storage | Planned |
| CheeseX Database | Managed database services | Planned |
| CheeseX Hosting | Websites and application hosting | Planned |
| CheeseX Networks | Private connectivity between services | Planned |
| CheeseX Clusters | Multi-node distributed applications | Planned |

## Architecture

- **Control plane:** API, identity, provider enrollment, service catalog, scheduler and usage accounting.
- **Provider nodes:** Linux and Windows agents that report capacity and run explicitly authorized workloads.
- **Workload layer:** container runtime, compute services, storage, databases, hosting and private networks.
- **Dashboard:** user and provider interface for deploying and managing services.

The current repository milestone implements the service catalog and a resource-aware placement planner. The planner selects an enrolled, online node with a fresh heartbeat and enough available CPU and memory. It does not yet reserve resources, persist a fleet registry, or deploy workloads; those require the authenticated control plane and durable state layer.

## Supported provider hosts

- Linux (initially targeting Debian, Ubuntu, Fedora and Arch Linux)
- Windows 10 and Windows 11 (64-bit)

## Build

Requires Go 1.23 or newer.

```sh
go test ./...
go build -o cheesex-node ./cmd/cheesex-node
./cheesex-node doctor
./cheesex-node serve
```

On Windows PowerShell:

```powershell
go test ./...
go build -o cheesex-node.exe ./cmd/cheesex-node
.\\cheesex-node.exe doctor
.\\cheesex-node.exe serve
```

## Local API

The agent listens on `127.0.0.1:9780` by default:

- `GET /health`
- `GET /v1/node/capacity`
- `GET /v1/platform/services`
- `POST /v1/scheduler/plan`

The local API is loopback-only. The scheduler endpoint is currently a planning operation over the node inventory supplied in the request; it does not launch workloads or expose provider machines to the public internet.

## Provider safety

- A provider's resources are not shared until the owner explicitly enrolls the node.
- Node eligibility requires online status, enrollment, sufficient free resources and a recent heartbeat.
- No remote command execution or automatic workload deployment is included.
- Future workload execution must use authenticated control-plane communication, explicit provider consent, quotas and workload isolation.

## License

MIT (see [LICENSE](LICENSE)).
