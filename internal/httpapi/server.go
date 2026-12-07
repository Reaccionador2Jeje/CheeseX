package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/Reaccionador2Jeje/CheeseX/internal/host"
)

func New() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "cheesex-node"})
	})
	mux.HandleFunc("GET /v1/node/capacity", func(w http.ResponseWriter, r *http.Request) {
		capacity, err := host.Collect()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "host capacity unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, capacity)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
