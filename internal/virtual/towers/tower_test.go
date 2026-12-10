package towers

import ("errors";"testing")

func sharedFixture() Tower {
 return Tower{ID:"tower-1",Name:"atdev-shared",Mode:ModeShared,Status:StatusActive,
  Capacity:Resources{CPUMilli:8000,MemoryMiB:8192},
  Allocations:[]Allocation{{ServiceID:"amazing",Resources:Resources{CPUMilli:2000,MemoryMiB:2048}}}}
}
func TestRemainingCapacity(t *testing.T){r,err:=sharedFixture().Remaining();if err!=nil{t.Fatal(err)};if r.CPUMilli!=6000||r.MemoryMiB!=6144{t.Fatalf("unexpected remaining: %+v",r)}}
func TestRejectOverAllocation(t *testing.T){v:=sharedFixture();v.Allocations=append(v.Allocations,Allocation{ServiceID:"link",Resources:Resources{CPUMilli:7000,MemoryMiB:7000}});if !errors.Is(v.Validate(),ErrCapacityExceeded){t.Fatal("expected capacity exceeded")}}
func TestDedicatedTowerEnforcesOwner(t *testing.T){
 v:=Tower{ID:"dedicated-1",Name:"mail",Mode:ModeDedicated,Status:StatusProvisioning,OwnerServiceID:"amazing-mail",Capacity:Resources{CPUMilli:2000,MemoryMiB:2048}}
 if v.CanAllocate("amazing",Resources{CPUMilli:500,MemoryMiB:512})==nil{t.Fatal("expected non-owner rejection")}
 if err:=v.CanAllocate("amazing-mail",Resources{CPUMilli:500,MemoryMiB:512});err!=nil{t.Fatalf("owner should be accepted: %v",err)}
}
func TestRejectDuplicateMembers(t *testing.T){v:=sharedFixture();v.Members=[]Member{{NodeID:"node-a"},{NodeID:"node-a"}};if !errors.Is(v.Validate(),ErrDuplicateMember){t.Fatal("expected duplicate member rejection")}}
func TestRejectSharedOwner(t *testing.T){v:=sharedFixture();v.OwnerServiceID="amazing";if v.Validate()==nil{t.Fatal("expected shared owner rejection")}}

func TestLinuxDistroCatalog(t *testing.T) {
 catalog:=LinuxCatalog()
 if len(catalog)<5 { t.Fatalf("expected at least five supported distributions, got %d",len(catalog)) }
 for _,id:=range []string{"ubuntu","debian","alpine","fedora","arch"} {
  distro,err:=ResolveLinuxDistro(id); if err!=nil {t.Fatalf("%s should resolve: %v",id,err)}
  if distro.Image=="" || distro.Version=="" {t.Fatalf("%s has incomplete image metadata: %+v",id,distro)}
 }
 if _,err:=ResolveLinuxDistro("unknown-linux");err==nil {t.Fatal("unknown distro must be rejected")}
}

func TestTowerLinuxProfileMustMatchCatalog(t *testing.T) {
 v:=sharedFixture()
 distro,_:=ResolveLinuxDistro("alpine")
 v.LinuxDistro=distro.ID; v.LinuxVersion=distro.Version; v.LinuxImage=distro.Image; v.LinuxStatus=LinuxSelected
 if err:=v.Validate();err!=nil {t.Fatalf("valid Linux profile rejected: %v",err)}
 v.LinuxImage="untrusted.example/other:latest"
 if err:=v.Validate();err==nil {t.Fatal("custom image must not bypass the distro catalog")}
}
