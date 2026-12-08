//go:build windows

package host

import (
	"fmt"
	"syscall"
	"unsafe"
)

type memoryStatusEx struct {
	Length                 uint32
	MemoryLoad             uint32
	TotalPhys              uint64
	AvailPhys              uint64
	TotalPageFile          uint64
	AvailPageFile          uint64
	TotalVirtual           uint64
	AvailVirtual           uint64
	AvailExtendedVirtual   uint64
}

func memory() (uint64, uint64, error) {
	status := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	proc := kernel32.NewProc("GlobalMemoryStatusEx")
	result, _, callErr := proc.Call(uintptr(unsafe.Pointer(&status)))
	if result == 0 {
		return 0, 0, fmt.Errorf("GlobalMemoryStatusEx: %w", callErr)
	}
	return status.TotalPhys, status.AvailPhys, nil
}
