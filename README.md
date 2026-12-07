# CheeseX

**CheeseX** is an open-source distributed compute network. Independent providers voluntarily contribute capacity from computers they own and explicitly enroll.

The first milestone is **CheeseX Node**, a Linux and Windows provider agent with local hardware inventory and a loopback-only status API.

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
.\cheesex-node.exe doctor
.\cheesex-node.exe serve
```

## Local API

The agent listens on `127.0.0.1:9780` by default:

- `GET /health`
- `GET /v1/node/capacity`

The first release intentionally binds to loopback only. It does not expose a provider machine to the public internet, accept remote workloads, or start virtual machines. Remote enrollment and isolated workload execution will be added only with authenticated control-plane communication, explicit provider consent, resource quotas and platform-specific isolation.

## Provider safety

- Nothing is shared until the owner explicitly enrolls the node.
- The initial agent only reports host capacity locally.
- The local API cannot be bound to a public interface.
- No remote command execution or arbitrary workload endpoint is included.

## License

MIT (see [LICENSE](LICENSE)).
