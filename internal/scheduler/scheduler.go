package scheduler

import (
	"errors"
	"sort"
	"time"
)

var ErrNoCapacity = errors.New("no eligible provider node has enough available capacity")

type Node struct {
	ID              string    `json:"id"`
	Online          bool      `json:"online"`
	Enrolled        bool      `json:"enrolled"`
	CPUTotal        int       `json:"cpu_total"`
	CPUAvailable    int       `json:"cpu_available"`
	MemoryTotalMB   uint64    `json:"memory_total_mb"`
	MemoryFreeMB    uint64    `json:"memory_available_mb"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Request struct {
	ServiceID     string `json:"service_id"`
	CPUCores      int    `json:"cpu_cores"`
	MemoryMB      uint64 `json:"memory_mb"`
}

type Plan struct {
	NodeID    string    `json:"node_id"`
	ServiceID string    `json:"service_id"`
	CPUCores  int       `json:"cpu_cores"`
	MemoryMB  uint64    `json:"memory_mb"`
	CreatedAt time.Time `json:"created_at"`
}

func Select(nodes []Node, request Request, now time.Time) (Plan, error) {
	if request.ServiceID == "" || request.CPUCores < 1 || request.MemoryMB < 1 {
		return Plan{}, errors.New("service_id, cpu_cores and memory_mb must be provided with positive resource values")
	}
	candidates := make([]Node, 0, len(nodes))
	for _, node := range nodes {
		if !node.Online || !node.Enrolled || node.ID == "" || node.CPUAvailable < request.CPUCores || node.MemoryFreeMB < request.MemoryMB {
			continue
		}
		// Nodes with stale heartbeats are not eligible for new placements.
		if node.UpdatedAt.IsZero() || now.Sub(node.UpdatedAt) > 90*time.Second || node.UpdatedAt.After(now.Add(30*time.Second)) {
			continue
		}
		candidates = append(candidates, node)
	}
	if len(candidates) == 0 {
		return Plan{}, ErrNoCapacity
	}
	// Best-fit placement: prefer the smallest node that can satisfy the request.
	sort.Slice(candidates, func(i, j int) bool {
		left := uint64(candidates[i].CPUAvailable)*candidates[i].MemoryFreeMB
		right := uint64(candidates[j].CPUAvailable)*candidates[j].MemoryFreeMB
		if left == right { return candidates[i].ID < candidates[j].ID }
		return left < right
	})
	return Plan{NodeID:candidates[0].ID, ServiceID:request.ServiceID, CPUCores:request.CPUCores, MemoryMB:request.MemoryMB, CreatedAt:now.UTC()}, nil
}
