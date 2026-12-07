package host

import (
	"fmt"
	"runtime"
	"time"
)

type Capacity struct {
	OS           string    `json:"os"`
	Architecture string    `json:"architecture"`
	CPUs         int       `json:"logical_cpus"`
	MemoryTotal  uint64    `json:"memory_total_bytes"`
	MemoryFree   uint64    `json:"memory_available_bytes"`
	CollectedAt  time.Time `json:"collected_at"`
}

func Collect() (Capacity, error) {
	total, available, err := memory()
	if err != nil {
		return Capacity{}, fmt.Errorf("read memory capacity: %w", err)
	}
	return Capacity{
		OS: runtime.GOOS, Architecture: runtime.GOARCH,
		CPUs: runtime.NumCPU(), MemoryTotal: total,
		MemoryFree: available, CollectedAt: time.Now().UTC(),
	}, nil
}
