package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/host"
	"github.com/Reaccionador2Jeje/CheeseX/internal/platform"
	"github.com/Reaccionador2Jeje/CheeseX/internal/registry"
	workload "github.com/Reaccionador2Jeje/CheeseX/internal/runtime"
	"github.com/Reaccionador2Jeje/CheeseX/internal/scheduler"
)

func New() http.Handler {
	stateDir := os.Getenv("CHEESEX_STATE_DIR")
	if stateDir == "" {
		if configDir, err := os.UserConfigDir(); err == nil { stateDir = filepath.Join(configDir, "CheeseX") } else { stateDir = filepath.Join(os.TempDir(), "cheesex") }
	}
	store, err := registry.Open(filepath.Join(stateDir, "registry.json"))
	if err != nil { store, _ = registry.Open(filepath.Join(os.TempDir(), "cheesex-fallback", "registry.json")) }
	return NewWithRegistry(store, os.Getenv("CHEESEX_ENROLLMENT_TOKEN"))
}

func NewWithRegistry(store *registry.Store, enrollmentToken string) http.Handler {
	mux := http.NewServeMux()
	engine := workload.New()
	mux.HandleFunc("GET /v1/containers", func(w http.ResponseWriter, r *http.Request) { listWorkloads(w,r,engine,"container") })
	mux.HandleFunc("POST /v1/containers", func(w http.ResponseWriter, r *http.Request) { createWorkload(w,r,engine,"container") })
	mux.HandleFunc("GET /v1/servers", func(w http.ResponseWriter, r *http.Request) { listWorkloads(w,r,engine,"server") })
	mux.HandleFunc("POST /v1/servers", func(w http.ResponseWriter, r *http.Request) { createWorkload(w,r,engine,"server") })
	for _, kind := range []string{"containers","servers"} {
		mux.HandleFunc("POST /v1/"+kind+"/{id}/{action}", func(w http.ResponseWriter,r *http.Request) {
			if err:=engine.Action(r.Context(),r.PathValue("id"),r.PathValue("action")); err!=nil { workloadError(w,err); return }
			writeJSON(w,http.StatusOK,map[string]string{"status":"ok","action":r.PathValue("action"),"id":r.PathValue("id")})
		})
		mux.HandleFunc("DELETE /v1/"+kind+"/{id}", func(w http.ResponseWriter,r *http.Request) {
			if err:=engine.Delete(r.Context(),r.PathValue("id")); err!=nil { workloadError(w,err); return }
			writeJSON(w,http.StatusOK,map[string]string{"status":"deleted","id":r.PathValue("id")})
		})
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status":"ok", "service":"cheesex-node"})
	})
	mux.HandleFunc("GET /v1/node/capacity", func(w http.ResponseWriter, r *http.Request) {
		capacity, err := host.Collect()
		if err != nil { writeJSON(w, http.StatusInternalServerError, map[string]string{"error":"host capacity unavailable"}); return }
		writeJSON(w, http.StatusOK, capacity)
	})
	mux.HandleFunc("GET /v1/platform/services", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"services":platform.Catalog()})
	})
	mux.HandleFunc("GET /v1/providers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"providers":store.List()})
	})
	mux.HandleFunc("POST /v1/providers/enroll", func(w http.ResponseWriter, r *http.Request) {
		if enrollmentToken == "" { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"provider enrollment is disabled; configure CHEESEX_ENROLLMENT_TOKEN"}); return }
		if !validBearer(r,enrollmentToken) { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"invalid enrollment credentials"}); return }
		var input struct {
			Name string `json:"name"`
			CPUTotal int `json:"cpu_total"`
			CPUAvailable int `json:"cpu_available"`
			MemoryTotalMB uint64 `json:"memory_total_mb"`
			MemoryFreeMB uint64 `json:"memory_available_mb"`
		}
		if err:=decodeBody(w,r,&input);err!=nil {writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid enrollment payload"});return}
		provider,token,err:=store.Enroll(strings.TrimSpace(input.Name),scheduler.Node{CPUTotal:input.CPUTotal,CPUAvailable:input.CPUAvailable,MemoryTotalMB:input.MemoryTotalMB,MemoryFreeMB:input.MemoryFreeMB})
		if err!=nil {writeJSON(w,http.StatusUnprocessableEntity,map[string]string{"error":err.Error()});return}
		writeJSON(w,http.StatusCreated,map[string]any{"provider":provider,"provider_token":token})
	})
	mux.HandleFunc("POST /v1/providers/{id}/heartbeat", func(w http.ResponseWriter,r *http.Request) {
		var input struct {
			CPUTotal int `json:"cpu_total"`
			CPUAvailable int `json:"cpu_available"`
			MemoryTotalMB uint64 `json:"memory_total_mb"`
			MemoryFreeMB uint64 `json:"memory_available_mb"`
		}
		if err:=decodeBody(w,r,&input);err!=nil {writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid heartbeat payload"});return}
		token:=bearer(r)
		provider,err:=store.Heartbeat(r.PathValue("id"),token,scheduler.Node{CPUTotal:input.CPUTotal,CPUAvailable:input.CPUAvailable,MemoryTotalMB:input.MemoryTotalMB,MemoryFreeMB:input.MemoryFreeMB})
		if err!=nil {
			status:=http.StatusUnauthorized
			if errors.Is(err,registry.ErrNotFound){status=http.StatusNotFound}
			writeJSON(w,status,map[string]string{"error":err.Error()});return
		}
		writeJSON(w,http.StatusOK,provider)
	})
	mux.HandleFunc("POST /v1/scheduler/plan", func(w http.ResponseWriter, r *http.Request) {
		var request scheduler.Request
		if err:=decodeBody(w,r,&request);err!=nil {writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid scheduler request"});return}
		plan,err:=scheduler.Select(store.SchedulerNodes(),request,time.Now())
		if err!=nil {
			status:=http.StatusUnprocessableEntity
			if errors.Is(err,scheduler.ErrNoCapacity){status=http.StatusConflict}
			writeJSON(w,status,map[string]string{"error":err.Error()});return
		}
		writeJSON(w,http.StatusOK,plan)
	})
	return mux
}

func decodeBody(w http.ResponseWriter,r *http.Request,target any)error{
	r.Body=http.MaxBytesReader(w,r.Body,1<<20)
	decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
func bearer(r *http.Request)string{
	value:=r.Header.Get("Authorization")
	if !strings.HasPrefix(value,"Bearer "){return ""}
	return strings.TrimSpace(strings.TrimPrefix(value,"Bearer "))
}
func validBearer(r *http.Request,expected string)bool{
	got:=bearer(r)
	return got!=""&&len(got)==len(expected)&&subtle.ConstantTimeCompare([]byte(got),[]byte(expected))==1
}
func writeJSON(w http.ResponseWriter,status int,value any){
	w.Header().Set("Content-Type","application/json; charset=utf-8")
	w.Header().Set("Cache-Control","no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func listWorkloads(w http.ResponseWriter,r *http.Request,engine *workload.Engine,kind string) {
	items,err:=engine.List(r.Context())
	if err!=nil { workloadError(w,err); return }
	filtered:=make([]workload.Workload,0,len(items))
	for _,item:=range items { if item.Kind==kind { filtered=append(filtered,item) } }
	writeJSON(w,http.StatusOK,map[string]any{kind+"s":filtered})
}

func createWorkload(w http.ResponseWriter,r *http.Request,engine *workload.Engine,kind string) {
	var input workload.CreateRequest
	if err:=decodeBody(w,r,&input);err!=nil { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid workload request"}); return }
	item,err:=engine.Create(r.Context(),input,strings.TrimSuffix(kind,"s"))
	if err!=nil { workloadError(w,err); return }
	writeJSON(w,http.StatusCreated,map[string]any{"workload":item})
}

func workloadError(w http.ResponseWriter,err error) {
	status:=http.StatusBadRequest
	if errors.Is(err,workload.ErrDockerUnavailable) { status=http.StatusServiceUnavailable }
	if errors.Is(err,workload.ErrNotManaged) { status=http.StatusForbidden }
	writeJSON(w,status,map[string]string{"error":err.Error()})
}
