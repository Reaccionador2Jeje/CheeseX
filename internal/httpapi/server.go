package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/host"
	"github.com/Reaccionador2Jeje/CheeseX/internal/platform"
	"github.com/Reaccionador2Jeje/CheeseX/internal/scheduler"
)

func New() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status":"ok", "service":"cheesex-node"})
	})
	mux.HandleFunc("GET /v1/node/capacity", func(w http.ResponseWriter, r *http.Request) {
		capacity, err := host.Collect()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error":"host capacity unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, capacity)
	})
	mux.HandleFunc("GET /v1/platform/services", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"services":platform.Catalog()})
	})
	mux.HandleFunc("POST /v1/scheduler/plan", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var input struct {
			Nodes []scheduler.Node `json:"nodes"`
			Request scheduler.Request `json:"request"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error":"invalid scheduler request"})
			return
		}
		plan, err := scheduler.Select(input.Nodes, input.Request, time.Now())
		if err != nil {
			status := http.StatusUnprocessableEntity
			if err == scheduler.ErrNoCapacity { status = http.StatusConflict }
			writeJSON(w, status, map[string]string{"error":err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, plan)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
