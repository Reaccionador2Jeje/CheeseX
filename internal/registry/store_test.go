package registry

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Reaccionador2Jeje/CheeseX/internal/scheduler"
)

func TestEnrollHeartbeatAndPersistence(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state","registry.json")
	store,err:=Open(path);if err!=nil{t.Fatal(err)}
	provider,token,err:=store.Enroll("test-node",scheduler.Node{CPUTotal:4,CPUAvailable:3,MemoryTotalMB:8192,MemoryFreeMB:4096})
	if err!=nil{t.Fatal(err)}
	if provider.ID==""||token==""{t.Fatal("expected generated provider identity and token")}
	if _,err:=store.Heartbeat(provider.ID,"wrong",scheduler.Node{CPUTotal:4,CPUAvailable:2,MemoryTotalMB:8192,MemoryFreeMB:2048});err==nil{t.Fatal("expected invalid token")}
	updated,err:=store.Heartbeat(provider.ID,token,scheduler.Node{CPUTotal:4,CPUAvailable:2,MemoryTotalMB:8192,MemoryFreeMB:2048})
	if err!=nil{t.Fatal(err)}
	if updated.CPUAvailable!=2{t.Fatalf("expected 2 available CPUs, got %d",updated.CPUAvailable)}
	reopened,err:=Open(path);if err!=nil{t.Fatal(err)}
	nodes:=reopened.SchedulerNodes()
	if len(nodes)!=1||nodes[0].CPUAvailable!=2{t.Fatalf("unexpected persisted nodes: %#v",nodes)}
}

func TestHeartbeatUnknownProvider(t *testing.T){
	store,err:=Open(filepath.Join(t.TempDir(),"registry.json"));if err!=nil{t.Fatal(err)}
	_,err=store.Heartbeat("missing","token",scheduler.Node{})
	if !errors.Is(err,ErrNotFound){t.Fatalf("expected ErrNotFound, got %v",err)}
}
