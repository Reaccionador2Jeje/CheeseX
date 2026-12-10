package towers

import (
 "errors"
 "fmt"
 "strings"
)

type Mode string
const (
 ModeShared Mode = "shared"
 ModeDedicated Mode = "dedicated"
)

type Status string
const (
 StatusProvisioning Status = "provisioning"
 StatusActive Status = "active"
 StatusDegraded Status = "degraded"
 StatusDeleting Status = "deleting"
)

var (
 ErrInvalidTower = errors.New("invalid virtual tower")
 ErrCapacityExceeded = errors.New("tower allocation exceeds capacity")
 ErrDuplicateMember = errors.New("duplicate tower member")
 ErrDuplicateService = errors.New("duplicate service allocation")
)

// Resources uses millicores for CPU (1000 = one logical CPU) and MiB for memory.
type Resources struct {
 CPUMilli int64 `json:"cpu_milli"`
 MemoryMiB int64 `json:"memory_mib"`
}

func (r Resources) Validate() error {
 if r.CPUMilli < 0 || r.MemoryMiB < 0 { return fmt.Errorf("%w: resource values cannot be negative", ErrInvalidTower) }
 return nil
}
func (r Resources) IsZero() bool { return r.CPUMilli == 0 && r.MemoryMiB == 0 }
func (r Resources) FitsWithin(limit Resources) bool { return r.CPUMilli <= limit.CPUMilli && r.MemoryMiB <= limit.MemoryMiB }
func (r Resources) Add(other Resources) Resources { return Resources{CPUMilli:r.CPUMilli+other.CPUMilli, MemoryMiB:r.MemoryMiB+other.MemoryMiB} }

type Member struct {
 NodeID string `json:"node_id"`
 Zone string `json:"zone,omitempty"`
}
type Allocation struct {
 ServiceID string `json:"service_id"`
 Resources Resources `json:"resources"`
}

// Tower is a logical capacity boundary. Member nodes do not share physical RAM or CPU.
type LinuxStatus string

const (
 LinuxNotSelected LinuxStatus = "not_selected"
 LinuxSelected LinuxStatus = "selected"
 LinuxQueued LinuxStatus = "queued"
 LinuxRunning LinuxStatus = "running"
 LinuxStopped LinuxStatus = "stopped"
 LinuxFailed LinuxStatus = "failed"
)

type LinuxDistro struct {
 ID string `json:"id"`
 Name string `json:"name"`
 Version string `json:"version"`
 Image string `json:"image"`
}

var linuxDistros = []LinuxDistro{
 {ID:"ubuntu",Name:"Ubuntu",Version:"24.04",Image:"docker.io/library/ubuntu:24.04"},
 {ID:"debian",Name:"Debian",Version:"trixie",Image:"docker.io/library/debian:trixie-slim"},
 {ID:"alpine",Name:"Alpine Linux",Version:"3.25",Image:"docker.io/library/alpine:3.25"},
 {ID:"fedora",Name:"Fedora",Version:"45",Image:"docker.io/library/fedora:45"},
 {ID:"arch",Name:"Arch Linux",Version:"rolling",Image:"docker.io/library/archlinux:latest"},
}

func LinuxCatalog() []LinuxDistro { result:=make([]LinuxDistro,len(linuxDistros)); copy(result,linuxDistros); return result }
func ResolveLinuxDistro(id string) (LinuxDistro,error) { for _,d:=range linuxDistros { if d.ID==strings.ToLower(strings.TrimSpace(id)) { return d,nil } }; return LinuxDistro{},fmt.Errorf("%w: unsupported Linux distribution %q",ErrInvalidTower,id) }

type Tower struct {
 ID string `json:"id"`
 Name string `json:"name"`
 Mode Mode `json:"mode"`
 Status Status `json:"status"`
 OwnerServiceID string `json:"owner_service_id,omitempty"`
 Capacity Resources `json:"capacity"`
 Members []Member `json:"members"`
 Allocations []Allocation `json:"allocations"`
 LinuxDistro string `json:"linux_distro,omitempty"`
 LinuxVersion string `json:"linux_version,omitempty"`
 LinuxImage string `json:"linux_image,omitempty"`
 LinuxStatus LinuxStatus `json:"linux_status"`
 LinuxContainerID string `json:"linux_container_id,omitempty"`
}

func (t Tower) Validate() error {
 if strings.TrimSpace(t.ID)=="" || strings.TrimSpace(t.Name)=="" { return fmt.Errorf("%w: id and name are required",ErrInvalidTower) }
 if t.Mode!=ModeShared && t.Mode!=ModeDedicated { return fmt.Errorf("%w: mode must be shared or dedicated",ErrInvalidTower) }
 switch t.Status { case StatusProvisioning,StatusActive,StatusDegraded,StatusDeleting: default: return fmt.Errorf("%w: unsupported status %q",ErrInvalidTower,t.Status) }
 if t.Capacity.CPUMilli<=0 || t.Capacity.MemoryMiB<=0 { return fmt.Errorf("%w: tower capacity must include positive CPU and memory",ErrInvalidTower) }
 if t.Mode==ModeDedicated && strings.TrimSpace(t.OwnerServiceID)=="" { return fmt.Errorf("%w: dedicated towers require an owner service",ErrInvalidTower) }
 if t.Mode==ModeShared && t.OwnerServiceID!="" { return fmt.Errorf("%w: shared towers cannot have an exclusive owner",ErrInvalidTower) }
 if t.LinuxDistro == "" { if t.LinuxImage != "" || t.LinuxVersion != "" || (t.LinuxStatus != "" && t.LinuxStatus != LinuxNotSelected) { return fmt.Errorf("%w: Linux image and version require a selected distribution",ErrInvalidTower) } } else { distro,err:=ResolveLinuxDistro(t.LinuxDistro); if err!=nil{return err}; if t.LinuxImage!=distro.Image || t.LinuxVersion!=distro.Version{return fmt.Errorf("%w: Linux image/version do not match selected distribution",ErrInvalidTower)}; switch t.LinuxStatus {case LinuxSelected,LinuxQueued,LinuxRunning,LinuxStopped,LinuxFailed: default:return fmt.Errorf("%w: invalid Linux status",ErrInvalidTower)} }

 seenNodes:=make(map[string]struct{},len(t.Members))
 for _,m:=range t.Members { id:=strings.TrimSpace(m.NodeID); if id=="" { return fmt.Errorf("%w: member node_id is required",ErrInvalidTower) }; if _,ok:=seenNodes[id];ok{return ErrDuplicateMember};seenNodes[id]=struct{}{} }

 seenServices:=make(map[string]struct{},len(t.Allocations))
 total:=Resources{}
 for _,a:=range t.Allocations {
  id:=strings.TrimSpace(a.ServiceID); if id=="" { return fmt.Errorf("%w: allocation service_id is required",ErrInvalidTower) }
  if _,ok:=seenServices[id];ok{return ErrDuplicateService};seenServices[id]=struct{}{}
  if t.Mode==ModeDedicated && id!=t.OwnerServiceID { return fmt.Errorf("%w: dedicated tower accepts allocations only for its owner",ErrInvalidTower) }
  if a.Resources.CPUMilli<=0 || a.Resources.MemoryMiB<=0 { return fmt.Errorf("%w: service allocations require positive CPU and memory",ErrInvalidTower) }
  total=total.Add(a.Resources)
 }
 if !total.FitsWithin(t.Capacity) { return ErrCapacityExceeded }
 return nil
}

func (t Tower) Remaining() (Resources,error) {
 if err:=t.Validate();err!=nil{return Resources{},err}
 used:=Resources{};for _,a:=range t.Allocations{used=used.Add(a.Resources)}
 return Resources{CPUMilli:t.Capacity.CPUMilli-used.CPUMilli,MemoryMiB:t.Capacity.MemoryMiB-used.MemoryMiB},nil
}

func (t Tower) CanAllocate(serviceID string,requested Resources) error {
 if err:=t.Validate();err!=nil{return err}
 if strings.TrimSpace(serviceID)=="" || requested.CPUMilli<=0 || requested.MemoryMiB<=0 { return fmt.Errorf("%w: service and positive CPU/memory are required",ErrInvalidTower) }
 if t.Mode==ModeDedicated && serviceID!=t.OwnerServiceID { return fmt.Errorf("%w: service does not own this dedicated tower",ErrInvalidTower) }
 remaining,err:=t.Remaining();if err!=nil{return err};if !requested.FitsWithin(remaining){return ErrCapacityExceeded}
 for _,a:=range t.Allocations{if a.ServiceID==serviceID{return ErrDuplicateService}}
 return nil
}
