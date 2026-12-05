package demoapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
)

// Conditions lets the operator set the city's delivery conditions (rain,
// heavy rain): every service stretches its estimates within seconds.
type Conditions struct {
	Client valkey.Client
	Reader *conditions.Reader
}

func (s *Server) handleGetConditions(w http.ResponseWriter, r *http.Request) {
	if s.cond == nil {
		http.Error(w, "conditions not configured", http.StatusServiceUnavailable)
		return
	}
	writeJSONOK(w, s.cond.Reader.Get(r.Context()))
}

func (s *Server) handleSetConditions(w http.ResponseWriter, r *http.Request) {
	if !allowedOrigin(r.Header.Get("Origin")) || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.cond == nil {
		http.Error(w, "conditions not configured", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	c, err := conditions.Set(r.Context(), s.cond.Client, req.Mode, time.Now())
	if errors.Is(err, conditions.ErrUnknownMode) {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.Error(w, "could not save conditions", http.StatusInternalServerError)
		return
	}
	s.log.Info("delivery conditions changed", "mode", c.Mode, "factor", c.Factor)
	writeJSONOK(w, c)
}
