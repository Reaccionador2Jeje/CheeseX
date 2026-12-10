package providerclient

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	cxruntime "github.com/Reaccionador2Jeje/CheeseX/internal/runtime"
	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/towers"
)

type linuxJob struct {
	ID string `json:"id"`
	TowerID string `json:"tower_id"`
	Distro string `json:"distro"`
	Image string `json:"image"`
	CPUMilli int64 `json:"cpu_milli"`
	MemoryMiB int64 `json:"memory_mib"`
}

type linuxClaimResponse struct { Job *linuxJob `json:"job"` }

func processLinuxJobs(ctx context.Context, client *http.Client, base string, creds credentials, logf func(string,...any)) error {
	claimURL:=fmt.Sprintf("%s/v1/providers/%s/cxvi/linux-jobs/claim",base,url.PathEscape(creds.ProviderID))
	var response linuxClaimResponse
	if err:=requestJSON(ctx,client,http.MethodPost,claimURL,creds.Token,map[string]any{},&response);err!=nil{return fmt.Errorf("claim CXVI Linux job: %w",err)}
	if response.Job==nil{return nil}
	job:=response.Job
	distro,err:=towers.ResolveLinuxDistro(job.Distro)
	if err==nil && distro.Image!=job.Image {err=fmt.Errorf("job image does not match the allowlisted %s distribution",job.Distro)}
	if err==nil && (job.CPUMilli<100 || job.MemoryMiB<64) {err=fmt.Errorf("job resource limits are invalid")}
	if err!=nil { _=reportLinuxJob(ctx,client,base,creds,*job,"failed","job validation failed: "+err.Error(),""); return err }
	engine:=cxruntime.New()
	if err=engine.Available(ctx);err!=nil { _=reportLinuxJob(ctx,client,base,creds,*job,"failed","Docker Engine is unavailable on this provider","");return err }
	if err=reportLinuxJob(ctx,client,base,creds,*job,"running","","");err!=nil{return err}
	container,err:=engine.StartLinuxTower(ctx,job.TowerID,job.Distro,towers.Resources{CPUMilli:job.CPUMilli,MemoryMiB:job.MemoryMiB})
	if err!=nil {
		_ = reportLinuxJob(ctx,client,base,creds,*job,"failed","Docker could not start the Linux tower container","")
		return err
	}
	if err=reportLinuxJob(ctx,client,base,creds,*job,"succeeded","",""+container.ContainerID);err!=nil{return err}
	if logf!=nil {logf("CXVI Linux tower %s is running on this provider (%s)",job.TowerID,job.Distro)}
	return nil
}

func reportLinuxJob(ctx context.Context,client *http.Client,base string,creds credentials,job linuxJob,status,message,containerID string) error {
	endpoint:=fmt.Sprintf("%s/v1/providers/%s/cxvi/linux-jobs/%s/status",base,url.PathEscape(creds.ProviderID),url.PathEscape(job.ID))
	payload:=map[string]any{"status":status}
	if strings.TrimSpace(message)!=""{payload["message"]=message}
	if strings.TrimSpace(containerID)!=""{payload["container_id"]=containerID}
	return requestJSON(ctx,client,http.MethodPost,endpoint,creds.Token,payload,nil)
}
