package simulator

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// MaxRiders caps all fleets together. Everything (Docker, Kafka, every
// service and the simulator itself) runs on one laptop; above ~1,000 riders
// the simulator competes with the system it is measuring for CPU.
const MaxRiders = 1_000

// Handler is the simulator's control API (used by the demo-api; loopback only):
//
//	GET  /status                     -> ManagerStatus (sandbox fleet + all app fleets)
//	POST /riders {"count": 600, "seed": 42}   sandbox fleet size
//	POST /jobs-rate {"perMinute": 10}         sandbox automatic jobs
//	POST /fleet {"count": 50, "jobsPerMinute": 6}   with Authorization: Bearer sk_...
//	     -> the fleet of the app owning that key, driving that app's own agents
//	GET  /fleet                      (same header) -> that app's AppFleet
//	PUT  /fleet/drivers {"drivers": [{"id": "d-1", "token": "at_…", "home": {"lat":…,"lng":…}}]}
//	     (same header) -> exactly these drivers of that app ride; for a platform
//	     that manages its own drivers and issues their tokens
func (m *Manager) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, m.Status())
	})
	mux.HandleFunc("POST /riders", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Count int    `json:"count"`
			Seed  uint64 `json:"seed"`
		}
		if !decode(w, r, &req) {
			return
		}
		if err := m.SetSandbox(req.Count, req.Seed); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, m.Status())
	})
	mux.HandleFunc("POST /jobs-rate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PerMinute int `json:"perMinute"`
		}
		if !decode(w, r, &req) {
			return
		}
		if req.PerMinute < 0 || req.PerMinute > MaxJobsPerMinute {
			http.Error(w, fmt.Sprintf("perMinute must be between 0 and %d", MaxJobsPerMinute), http.StatusBadRequest)
			return
		}
		m.Sandbox().SetJobsPerMinute(req.PerMinute)
		writeJSON(w, http.StatusOK, m.Status())
	})
	mux.HandleFunc("POST /fleet", func(w http.ResponseWriter, r *http.Request) {
		key, ok := bearer(w, r)
		if !ok {
			return
		}
		var req struct {
			Count         int `json:"count"`
			JobsPerMinute int `json:"jobsPerMinute"`
		}
		if !decode(w, r, &req) {
			return
		}
		if req.JobsPerMinute < 0 || req.JobsPerMinute > MaxJobsPerMinute {
			http.Error(w, fmt.Sprintf("jobsPerMinute must be between 0 and %d", MaxJobsPerMinute), http.StatusBadRequest)
			return
		}
		fleet, err := m.SetAppFleet(r.Context(), key, req.Count, req.JobsPerMinute)
		writeFleet(w, fleet, err)
	})
	mux.HandleFunc("GET /fleet", func(w http.ResponseWriter, r *http.Request) {
		key, ok := bearer(w, r)
		if !ok {
			return
		}
		fleet, err := m.AppFleetFor(r.Context(), key)
		writeFleet(w, fleet, err)
	})
	mux.HandleFunc("PUT /fleet/drivers", func(w http.ResponseWriter, r *http.Request) {
		key, ok := bearer(w, r)
		if !ok {
			return
		}
		var req struct {
			Drivers []struct {
				ID    string      `json:"id"`
				Token string      `json:"token"`
				Home  *geo.LatLng `json:"home"`
			} `json:"drivers"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		creds := make([]Credential, 0, len(req.Drivers))
		for _, d := range req.Drivers {
			if d.ID == "" || d.Token == "" {
				http.Error(w, "each driver needs id and token", http.StatusBadRequest)
				return
			}
			creds = append(creds, Credential{ID: d.ID, Token: d.Token, Home: d.Home})
		}
		fleet, err := m.SetAppDrivers(r.Context(), key, creds)
		writeFleet(w, fleet, err)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

func bearer(w http.ResponseWriter, r *http.Request) (string, bool) {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || key == "" {
		http.Error(w, "send the app's secret key: Authorization: Bearer sk_...", http.StatusUnauthorized)
		return "", false
	}
	return key, true
}

func writeFleet(w http.ResponseWriter, fleet AppFleet, err error) {
	var apiErr *APIError
	switch {
	case errors.As(err, &apiErr):
		http.Error(w, apiErr.Message, apiErr.Status)
	case errors.Is(err, ErrOverCapacity):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadGateway)
	default:
		writeJSON(w, http.StatusOK, fleet)
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(v); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
