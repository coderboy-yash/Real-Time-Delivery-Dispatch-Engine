package simulator

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// MaxRiders caps the fleet. Everything (Docker, Kafka, every service and the
// simulator itself) runs on one laptop; above ~1,000 riders the simulator
// competes with the system it is measuring for CPU.
const MaxRiders = 1_000

// Handler is the simulator's control API (used by the demo-api):
//
//	GET  /status            -> Status
//	POST /riders {"count": 600, "seed": 42}   (max MaxRiders)
//	POST /jobs-rate {"perMinute": 10}         (automatic jobs, max MaxJobsPerMinute)
func (f *Fleet) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, f.Status())
	})
	mux.HandleFunc("POST /riders", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Count int    `json:"count"`
			Seed  uint64 `json:"seed"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.Count < 0 || req.Count > MaxRiders {
			http.Error(w, fmt.Sprintf("count must be between 0 and %d", MaxRiders), http.StatusBadRequest)
			return
		}
		f.SetTarget(req.Count, req.Seed)
		writeJSON(w, f.Status())
	})
	mux.HandleFunc("POST /jobs-rate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PerMinute int `json:"perMinute"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.PerMinute < 0 || req.PerMinute > MaxJobsPerMinute {
			http.Error(w, fmt.Sprintf("perMinute must be between 0 and %d", MaxJobsPerMinute), http.StatusBadRequest)
			return
		}
		f.SetJobsPerMinute(req.PerMinute)
		writeJSON(w, f.Status())
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
