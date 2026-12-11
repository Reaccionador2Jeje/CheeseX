package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/persistence"
	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/towers"
)

type cxviRepository interface {
	CreateTower(context.Context, towers.Tower, string) (towers.Tower,error)
	ListTowers(context.Context) ([]towers.Tower,error)
	GetTower(context.Context,string) (towers.Tower,error)
	Allocate(context.Context,string,towers.Allocation,string) (towers.Tower,error)
 SelectLinux(context.Context,string,string,string) (towers.Tower,error)
 SetLinuxRuntime(context.Context,string,towers.LinuxStatus,string,string) (towers.Tower,error)
}

func mountCXVI(mux *http.ServeMux) {
	databaseURL:=strings.TrimSpace(os.Getenv("DATABASE_URL"))
	token:=strings.TrimSpace(os.Getenv("CHEESEX_CXVI_TOKEN"))
	var repo cxviRepository
	if databaseURL!="" {
		ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
		store,err:=persistence.Open(ctx,databaseURL)
		cancel()
		if err!=nil { log.Printf("CXVI persistence unavailable: %v",err) } else { repo=store }
	}
	authorized:=func(w http.ResponseWriter,r *http.Request) bool {
		if token=="" { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"CXVI API is disabled; configure CHEESEX_CXVI_TOKEN"});return false }
		if !validBearer(r,token) { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"invalid CXVI credentials"});return false }
		if repo==nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"CXVI PostgreSQL is unavailable; check DATABASE_URL and database connectivity"});return false }
		return true
	}

	cloudLinux := newCloudLinuxClient(token)
	mux.HandleFunc("POST /v1/towers/{id}/linux/start",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if tower.LinuxDistro==""{writeJSON(w,http.StatusConflict,map[string]string{"error":"select Debian Linux before starting the tower"});return}
		if tower.LinuxDistro!="debian"{writeJSON(w,http.StatusUnprocessableEntity,map[string]string{"error":"the cloud runtime currently supports Debian 13 (Trixie) only"});return}
		if tower.LinuxStatus==towers.LinuxRunning {
			state,statusErr:=cloudLinux.status(r.Context(),tower.ID)
			if statusErr==nil && cloudRuntimeRunning(state) {writeJSON(w,http.StatusOK,map[string]any{"tower":tower,"runtime":state});return}
		}
		state,err:=cloudLinux.start(r.Context(),tower)
		if err!=nil{
			_,_=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxFailed,"","control-plane")
			writeJSON(w,http.StatusBadGateway,map[string]string{"error":err.Error()})
			return
		}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxRunning,"","control-plane")
		if err!=nil{
			_,_=cloudLinux.stop(r.Context(),tower.ID)
			writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"cloud tower started but Neon state could not be saved; tower was stopped with its snapshot preserved"})
			return
		}
		writeJSON(w,http.StatusCreated,map[string]any{"tower":updated,"runtime":state})
	})
	mux.HandleFunc("DELETE /v1/towers/{id}/linux/container",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if tower.LinuxDistro==""{writeJSON(w,http.StatusConflict,map[string]string{"error":"tower has no selected Linux distribution"});return}
		state,err:=cloudLinux.stop(r.Context(),tower.ID)
		if err!=nil{writeJSON(w,http.StatusBadGateway,map[string]string{"error":err.Error()});return}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxStopped,"","control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":updated,"runtime":state,"status":"stopped_snapshot_preserved"})
	})
	mux.HandleFunc("POST /v1/towers/{id}/linux/stop",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if tower.LinuxDistro==""{writeJSON(w,http.StatusConflict,map[string]string{"error":"tower has no selected Linux distribution"});return}
		state,err:=cloudLinux.stop(r.Context(),tower.ID)
		if err!=nil{writeJSON(w,http.StatusBadGateway,map[string]string{"error":err.Error()});return}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxStopped,"","control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":updated,"runtime":state,"status":"stopped"})
	})
	mux.HandleFunc("GET /v1/towers/{id}/linux/runtime",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		state,err:=cloudLinux.status(r.Context(),tower.ID)
		if err!=nil{writeJSON(w,http.StatusBadGateway,map[string]string{"error":err.Error()});return}
		status:=towers.LinuxStopped
		if cloudRuntimeRunning(state){status=towers.LinuxRunning}
		if _,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,status,"","control-plane");err!=nil{cxviError(w,err);return}
		updated,err:=repo.GetTower(r.Context(),tower.ID);if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":updated,"runtime":state})
	})
	mux.HandleFunc("POST /v1/towers/{id}/linux/exec",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if tower.LinuxDistro!="debian"{writeJSON(w,http.StatusConflict,map[string]string{"error":"select and start a Debian cloud tower first"});return}
		var input struct { Command []string `json:"command"` }
		if err:=decodeBody(w,r,&input);err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid command payload"});return}
		if len(input.Command)==0||len(input.Command)>16{writeJSON(w,http.StatusUnprocessableEntity,map[string]string{"error":"command must contain 1-16 argv elements"});return}
		for _,arg:=range input.Command{if strings.TrimSpace(arg)==""||len(arg)>1024{writeJSON(w,http.StatusUnprocessableEntity,map[string]string{"error":"command arguments must be non-empty and at most 1024 characters"});return}}
		result,err:=cloudLinux.runCommand(r.Context(),tower.ID,input.Command)
		if err!=nil{writeJSON(w,http.StatusBadGateway,map[string]string{"error":err.Error()});return}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxRunning,"","control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":updated,"result":result})
	})
	mux.HandleFunc("GET /v1/linux/distros",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		catalog:=[]towers.LinuxDistro{{ID:"debian",Name:"Debian",Version:"13 (Trixie)",Image:"cloudflare/debian-trixie"}}
		writeJSON(w,http.StatusOK,map[string]any{"distributions":catalog,"runtime":"cloudflare-container","provider_required":false})
	})
	mux.HandleFunc("PUT /v1/towers/{id}/linux",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		var input struct { Distro string `json:"distro"` }
		if err:=decodeBody(w,r,&input);err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid Linux distro selection"});return}
		distro:=strings.ToLower(strings.TrimSpace(input.Distro))
		if distro!="debian"{writeJSON(w,http.StatusUnprocessableEntity,map[string]string{"error":"cloud runtime currently supports Debian 13 (Trixie)"});return}
		current,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if current.LinuxDistro!=""&&current.LinuxDistro!=distro{writeJSON(w,http.StatusConflict,map[string]string{"error":"stop and remove the current Linux profile before changing distributions"});return}
		if current.LinuxDistro==distro{writeJSON(w,http.StatusOK,map[string]any{"tower":current,"message":"Debian is already selected for this tower."});return}
		item,err:=repo.SelectLinux(r.Context(),r.PathValue("id"),distro,"control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":item,"message":"Debian selected. Start it with POST /v1/towers/{id}/linux/start; no local Docker node is required."})
	})
	mux.HandleFunc("GET /v1/towers",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		items,err:=repo.ListTowers(r.Context());if err!=nil{writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"could not list virtual towers"});return}
		writeJSON(w,http.StatusOK,map[string]any{"towers":items})
	})
	mux.HandleFunc("POST /v1/towers",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		var input struct {
			Name string `json:"name"`
			Mode towers.Mode `json:"mode"`
			OwnerServiceID string `json:"owner_service_id"`
			Capacity towers.Resources `json:"capacity"`
			Members []towers.Member `json:"members"`
			Allocations []towers.Allocation `json:"allocations"`
		}
		if err:=decodeBody(w,r,&input);err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid tower payload"});return}
		tower:=towers.Tower{Name:strings.TrimSpace(input.Name),Mode:input.Mode,Status:towers.StatusProvisioning,OwnerServiceID:strings.TrimSpace(input.OwnerServiceID),Capacity:input.Capacity,Members:input.Members,Allocations:input.Allocations}
		created,err:=repo.CreateTower(r.Context(),tower,"control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusCreated,map[string]any{"tower":created})
	})
	mux.HandleFunc("GET /v1/towers/{id}",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		item,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":item})
	})
	mux.HandleFunc("POST /v1/towers/{id}/allocations",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		var input towers.Allocation
		if err:=decodeBody(w,r,&input);err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid allocation payload"});return}
		item,err:=repo.Allocate(r.Context(),r.PathValue("id"),input,"control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusCreated,map[string]any{"tower":item})
	})
}

func cxviError(w http.ResponseWriter,err error) {
	switch {
	case errors.Is(err,persistence.ErrNotFound):
		writeJSON(w,http.StatusNotFound,map[string]string{"error":err.Error()})
	case errors.Is(err,persistence.ErrConflict),errors.Is(err,towers.ErrCapacityExceeded),errors.Is(err,towers.ErrDuplicateService):
		writeJSON(w,http.StatusConflict,map[string]string{"error":err.Error()})
	case errors.Is(err,towers.ErrInvalidTower),errors.Is(err,towers.ErrDuplicateMember):
		writeJSON(w,http.StatusUnprocessableEntity,map[string]string{"error":err.Error()})
	default:
		log.Printf("CXVI request failed: %v",err)
		writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"CXVI operation failed"})
	}
}
