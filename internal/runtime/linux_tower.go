package runtime

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/towers"
)

var ErrLinuxTowerNotManaged = errors.New("Linux tower container is not managed by CheeseX")

type LinuxTowerRuntime struct {
	TowerID string `json:"tower_id"`
	ContainerID string `json:"container_id"`
	Name string `json:"name"`
	Distro string `json:"distro"`
	Image string `json:"image"`
	State string `json:"state"`
}

func LinuxTowerName(towerID string) (string,error) {
	if !namePattern.MatchString(towerID) {
		return "", errors.New("invalid tower id for Linux container")
	}
	name := "cxvi-" + towerID
	if !namePattern.MatchString(name) {
		return "", errors.New("tower id is too long for a Docker container name")
	}
	return name,nil
}

// StartLinuxTower runs an allowlisted distribution image with no network or published ports.
func (e *Engine) StartLinuxTower(ctx context.Context, towerID, distroID string, capacity towers.Resources) (LinuxTowerRuntime,error) {
	distro,err:=towers.ResolveLinuxDistro(distroID)
	if err!=nil{return LinuxTowerRuntime{},err}
	name,err:=LinuxTowerName(towerID)
	if err!=nil{return LinuxTowerRuntime{},err}
	if capacity.CPUMilli < 100 || capacity.MemoryMiB < 64 || capacity.MemoryMiB > 262144 {
		return LinuxTowerRuntime{},errors.New("Linux tower requires at least 100 millicores and 64 MiB, with memory capped at 262144 MiB")
	}
	if existing,existingErr:=e.LinuxTowerStatus(ctx,towerID); existingErr==nil {
		if existing.Distro!=distro.ID { return LinuxTowerRuntime{},errors.New("existing Linux container uses a different distribution; remove it before changing the tower distro") }
		if existing.State=="running" { existing.Image=distro.Image; return existing,nil }
		if _,startErr:=e.run(ctx,"start",existing.Name);startErr!=nil{return LinuxTowerRuntime{},fmt.Errorf("restart Linux tower container: %w",startErr)}
		existing.State="running";existing.Image=distro.Image;return existing,nil
	}
	cpu:=strconv.FormatFloat(float64(capacity.CPUMilli)/1000,'f',3,64)
	cpu=strings.TrimRight(strings.TrimRight(cpu,"0"),".")
	memory:=strconv.FormatInt(capacity.MemoryMiB,10)+"m"
	args:=[]string{
		"run","-d","--name",name,
		"--label","cheesex.managed=true",
		"--label","cheesex.kind=cxvi-linux",
		"--label","cheesex.cxvi=true",
		"--label","cheesex.tower_id="+towerID,
		"--label","cheesex.linux.distro="+distro.ID,
		"--restart","unless-stopped",
		"--cpus",cpu,
		"--memory",memory,
		"--memory-swap",memory,
		"--pids-limit","128",
		"--cap-drop","ALL",
		"--security-opt","no-new-privileges:true",
		"--tmpfs","/tmp:rw,noexec,nosuid,size=64m",
		distro.Image,
		"tail","-f","/dev/null",
	}
	output,err:=e.run(ctx,args...)
	if err!=nil{return LinuxTowerRuntime{},fmt.Errorf("start Linux tower container: %w",err)}
	return LinuxTowerRuntime{TowerID:towerID,ContainerID:strings.TrimSpace(output),Name:name,Distro:distro.ID,Image:distro.Image,State:"running"},nil
}

func (e *Engine) LinuxTowerStatus(ctx context.Context,towerID string) (LinuxTowerRuntime,error) {
	name,err:=LinuxTowerName(towerID);if err!=nil{return LinuxTowerRuntime{},err}
	out,err:=e.run(ctx,"inspect","--format","{{.Id}}|{{.State.Status}}|{{ index .Config.Labels \"cheesex.cxvi\" }}|{{ index .Config.Labels \"cheesex.linux.distro\" }}",name)
	if err!=nil{return LinuxTowerRuntime{},err}
	parts:=strings.Split(strings.TrimSpace(out),"|")
	if len(parts)!=4 || parts[2]!="true" {return LinuxTowerRuntime{},ErrLinuxTowerNotManaged}
	distro,err:=towers.ResolveLinuxDistro(parts[3]);if err!=nil{return LinuxTowerRuntime{},err}
	return LinuxTowerRuntime{TowerID:towerID,ContainerID:parts[0],Name:name,State:parts[1],Distro:parts[3],Image:distro.Image},nil
}

func (e *Engine) StopLinuxTower(ctx context.Context,towerID string) error {
	state,err:=e.LinuxTowerStatus(ctx,towerID);if err!=nil{return err}
	if state.State=="running" { _,err=e.run(ctx,"stop",state.Name);return err }
	return nil
}

func (e *Engine) DeleteLinuxTower(ctx context.Context,towerID string) error {
	state,err:=e.LinuxTowerStatus(ctx,towerID);if err!=nil{return err}
	_,err=e.run(ctx,"rm","--force",state.Name)
	return err
}
