# CheeseX Virtual Infrastructure (CXVI) Core

CXVI Core is the domain foundation for logical virtual towers. It is independent from HTTP, Cloudflare D1, Docker, and provider-agent transport.

## Tower modes
- `shared`: multiple service identities can receive separate allocations from one tower.
- `dedicated`: exactly one owner service may receive allocations from the tower.

A tower is a logical capacity boundary, not a promise of shared physical memory or a single distributed operating-system instance. A tower may store a selected Linux container profile; its container must run on one eligible provider node rather than spanning nodes.

## Resource units
- CPU: millicores (`1000 = 1 logical CPU`).
- Memory: MiB.

Tower capacity is the maximum allocatable budget. Allocations must be positive and their aggregate must fit within that budget. Actual placement must additionally verify live provider capacity and runtime compatibility.

## Domain package
The initial Go domain package is `internal/virtual/towers`:
- `Tower.Validate`: validates identity, mode, lifecycle status, members, allocations, and capacity.
- `Tower.Remaining`: calculates unallocated capacity.
- `Tower.CanAllocate`: checks a proposed service allocation and dedicated ownership.
- `Resources`: CPU/memory value type with explicit units.
- `LinuxCatalog` / `ResolveLinuxDistro`: allowlisted distro images for Ubuntu 24.04, Debian Bookworm, Alpine 3.22, Fedora 43 and Arch Linux rolling.
- Linux selection is stored as a tower profile (`linux_distro`, `linux_version`, `linux_image`, `linux_status`).

## Lifecycle
- `provisioning`: being created or configured.
- `active`: eligible for new allocations.
- `degraded`: exists but has reduced healthy capacity.
- `deleting`: rejects new allocations while cleanup is pending.

## Safety and implementation boundaries
This package performs domain validation only. Selecting a distro does not start a container. Container creation, provider placement, command access, and lifecycle reconciliation require the provider job/execution layer; no tower is reported as running merely because an image was selected.
