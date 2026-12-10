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
 workload "github.com/Reaccionador2Jeje/CheeseX/internal/runtime"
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


	linuxEngine:=workload.New()
	mux.HandleFunc("POST /v1/towers/{id}/linux/start",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if tower.LinuxDistro==""{writeJSON(w,http.StatusConflict,map[string]string{"error":"select a Linux distribution before starting the tower"});return}
		if tower.LinuxStatus==towers.LinuxRunning {
			state,statusErr:=linuxEngine.LinuxTowerStatus(r.Context(),tower.ID)
			if statusErr==nil {writeJSON(w,http.StatusOK,map[string]any{"tower":tower,"runtime":state});return}
		}
		if err:=linuxEngine.Available(r.Context());err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"Docker Engine is unavailable on this CheeseX node"});return}
		state,err:=linuxEngine.StartLinuxTower(r.Context(),tower.ID,tower.LinuxDistro,tower.Capacity)
		if err!=nil{
			_,_=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxFailed,"","control-plane")
			writeJSON(w,http.StatusBadGateway,map[string]string{"error":"could not start Linux container; check Docker Engine and image availability"})
			return
		}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxRunning,state.ContainerID,"control-plane")
		if err!=nil{_ = linuxEngine.DeleteLinuxTower(r.Context(),tower.ID);writeJSON(w,http.StatusInternalServerError,map[string]string{"error":"container started but tower state could not be saved; container was removed"});return}
		writeJSON(w,http.StatusCreated,map[string]any{"tower":updated,"runtime":state})
	})
	mux.HandleFunc("DELETE /v1/towers/{id}/linux/container",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if err:=linuxEngine.DeleteLinuxTower(r.Context(),tower.ID);err!=nil{writeJSON(w,http.StatusBadGateway,map[string]string{"error":"could not remove Linux container; verify that it exists on this node"});return}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxSelected,"","control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":updated,"status":"container_removed"})
	})
	mux.HandleFunc("POST /v1/towers/{id}/linux/stop",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if tower.LinuxDistro==""{writeJSON(w,http.StatusConflict,map[string]string{"error":"tower has no selected Linux distribution"});return}
		if err:=linuxEngine.StopLinuxTower(r.Context(),tower.ID);err!=nil{writeJSON(w,http.StatusBadGateway,map[string]string{"error":"could not stop Linux container; verify this tower is running on this node"});return}
		updated,err:=repo.SetLinuxRuntime(r.Context(),tower.ID,towers.LinuxStopped,tower.LinuxContainerID,"control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":updated,"status":"stopped"})
	})
	mux.HandleFunc("GET /v1/towers/{id}/linux/runtime",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		tower,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		state,err:=linuxEngine.LinuxTowerStatus(r.Context(),tower.ID);if err!=nil{writeJSON(w,http.StatusNotFound,map[string]string{"error":"Linux container is not present on this node"});return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":tower,"runtime":state})
	})

	mux.HandleFunc("GET /v1/linux/distros",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		writeJSON(w,http.StatusOK,map[string]any{"distributions":towers.LinuxCatalog(),"runtime":"docker-container"})
	})
	mux.HandleFunc("PUT /v1/towers/{id}/linux",func(w http.ResponseWriter,r *http.Request){
		if !authorized(w,r){return}
		var input struct { Distro string `json:"distro"` }
		if err:=decodeBody(w,r,&input);err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid Linux distro selection"});return}
		current,err:=repo.GetTower(r.Context(),r.PathValue("id"));if err!=nil{cxviError(w,err);return}
		if current.LinuxContainerID!="" && current.LinuxDistro!=input.Distro {writeJSON(w,http.StatusConflict,map[string]string{"error":"remove the existing Linux container before changing its distribution"});return}
		item,err:=repo.SelectLinux(r.Context(),r.PathValue("id"),input.Distro,"control-plane")
		if err!=nil{cxviError(w,err);return}
		writeJSON(w,http.StatusOK,map[string]any{"tower":item,"message":"Linux distribution selected. Start it with POST /v1/towers/{id}/linux/start."})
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
