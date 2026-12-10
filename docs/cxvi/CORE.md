# CheeseX Virtual Infrastructure (CXVI) Core

CXVI Core is the domain foundation for logical virtual towers. It is independent from HTTP, Cloudflare D1, Docker, and provider-agent transport.

## Tower modes
- `shared`: multiple service identities can receive separate allocations from one tower.
- `dedicated`: exactly one owner service may receive allocations from the tower.

A tower is a logical capacity boundary, not a promise of shared physical memory or a single distributed operating-system instance. Workloads are eventually placed on individual provider nodes by the scheduler.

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

## Lifecycle
- `provisioning`: being created or configured.
- `active`: eligible for new allocations.
- `degraded`: exists but has reduced healthy capacity.
- `deleting`: rejects new allocations while cleanup is pending.

## Safety and implementation boundaries
This package performs domain validation only. It does not create containers, execute commands, reserve provider capacity, or claim that a tower is online. The next layer adds persistence and authenticated Control Plane endpoints. Scheduler placement will reconcile tower allocations with fresh provider heartbeats and existing reservations.
