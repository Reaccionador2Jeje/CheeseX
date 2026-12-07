package scheduler

import (
	"testing"
	"time"
)

func TestSelectChoosesSmallestEligibleNode(t *testing.T) {
	now := time.Now()
	nodes := []Node{
		{ID:"large", Online:true, Enrolled:true, CPUAvailable:16, MemoryFreeMB:32768, UpdatedAt:now},
		{ID:"small", Online:true, Enrolled:true, CPUAvailable:4, MemoryFreeMB:8192, UpdatedAt:now},
		{ID:"offline", Online:false, Enrolled:true, CPUAvailable:4, MemoryFreeMB:8192, UpdatedAt:now},
	}
	plan, err := Select(nodes, Request{ServiceID:"containers", CPUCores:2, MemoryMB:1024}, now)
	if err != nil { t.Fatal(err) }
	if plan.NodeID != "small" { t.Fatalf("expected small node, got %q", plan.NodeID) }
}

func TestSelectRejectsUnenrolledAndStaleNodes(t *testing.T) {
	now := time.Now()
	nodes := []Node{
		{ID:"not-enrolled", Online:true, Enrolled:false, CPUAvailable:8, MemoryFreeMB:8192, UpdatedAt:now},
		{ID:"stale", Online:true, Enrolled:true, CPUAvailable:8, MemoryFreeMB:8192, UpdatedAt:now.Add(-2*time.Minute)},
	}
	if _, err := Select(nodes, Request{ServiceID:"compute", CPUCores:1, MemoryMB:512}, now); err != ErrNoCapacity {
		t.Fatalf("expected ErrNoCapacity, got %v", err)
	}
}

func TestSelectValidatesRequest(t *testing.T) {
	if _, err := Select(nil, Request{ServiceID:"compute"}, time.Now()); err == nil {
		t.Fatal("expected validation error")
	}
}
