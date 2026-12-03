package jobsapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
)

// Agent statuses in API JSON.
const (
	AgentOffline     = "offline"     // not connected / no recent location
	AgentAvailable   = "available"   // online and free for offers
	AgentOffered     = "offered"     // has an offer to answer
	AgentOnJob       = "on_job"      // doing a delivery
	AgentDeactivated = "deactivated" // blocked by its app
)

// maxBulkAgents caps one POST /v1/agents/bulk.
const maxBulkAgents = 500

// AgentView is an agent in API JSON, with its live state.
type AgentView struct {
	agents.Agent
	Status   string `json:"status"`
	Position *Point `json:"position,omitempty"`
	Token    string `json:"token,omitempty"` // only when just issued
}

func (a *API) agentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/agents", a.secret(a.createAgent))
	mux.HandleFunc("POST /v1/agents/bulk", a.secret(a.bulkAgents))
	mux.HandleFunc("GET /v1/agents", a.secret(a.listAgents))
	mux.HandleFunc("GET /v1/agents/{id}", a.secret(a.getAgent))
	mux.HandleFunc("POST /v1/agents/{id}/token", a.secret(a.agentToken))
	mux.HandleFunc("POST /v1/agents/{id}/deactivate", a.secret(a.setAgentActive(false)))
	mux.HandleFunc("POST /v1/agents/{id}/activate", a.secret(a.setAgentActive(true)))
}

func (a *API) createAgent(w http.ResponseWriter, r *http.Request) {
	var in agents.New
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ag, token, err := a.agents.Create(r.Context(), callerOf(r).App.ID, in)
	if a.agentError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, AgentView{Agent: ag, Status: AgentOffline, Token: token})
}

func (a *API) bulkAgents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agents []agents.New `json:"agents"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Agents) == 0 || len(req.Agents) > maxBulkAgents {
		writeError(w, http.StatusUnprocessableEntity, "send 1–500 agents per call")
		return
	}
	list, tokens, err := a.agents.Upsert(r.Context(), callerOf(r).App.ID, req.Agents)
	if a.agentError(w, err) {
		return
	}
	views, err := a.withLive(r, list)
	if err != nil {
		a.log.Warn("live agent state unavailable", "error", err)
	}
	for i := range views {
		views[i].Token = tokens[i]
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": views})
}

func (a *API) listAgents(w http.ResponseWriter, r *http.Request) {
	list, err := a.agents.List(r.Context(), callerOf(r).App.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list agents")
		return
	}
	views, err := a.withLive(r, list)
	if err != nil {
		a.log.Warn("live agent state unavailable", "error", err)
	}
	counts := map[string]int{}
	for _, v := range views {
		counts[v.Status]++
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": views, "counts": counts})
}

func (a *API) getAgent(w http.ResponseWriter, r *http.Request) {
	ag, err := a.agents.Get(r.Context(), callerOf(r).App.ID, r.PathValue("id"))
	if a.agentError(w, err) {
		return
	}
	views, _ := a.withLive(r, []agents.Agent{ag})
	writeJSON(w, http.StatusOK, views[0])
}

// agentToken issues a new login token (e.g. the agent got a new phone).
// Earlier tokens stay valid until they expire; deactivate to block them.
func (a *API) agentToken(w http.ResponseWriter, r *http.Request) {
	ag, err := a.agents.Get(r.Context(), callerOf(r).App.ID, r.PathValue("id"))
	if a.agentError(w, err) {
		return
	}
	if !ag.Active {
		writeError(w, http.StatusConflict, "agent is deactivated; activate it first")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"agentId": ag.ID, "token": a.agents.Token(ag)})
}

func (a *API) setAgentActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ag, err := a.agents.SetActive(r.Context(), callerOf(r).App.ID, r.PathValue("id"), active)
		if a.agentError(w, err) {
			return
		}
		views, _ := a.withLive(r, []agents.Agent{ag})
		writeJSON(w, http.StatusOK, views[0])
	}
}

// agentError writes the response for err and reports whether there was one.
func (a *API) agentError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, agents.ErrNotFound):
		writeError(w, http.StatusNotFound, "agent not found")
	case errors.Is(err, agents.ErrDuplicate):
		writeError(w, http.StatusConflict, "an agent with this externalId already exists")
	case errors.Is(err, agents.ErrInvalid):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		a.log.Error("agents call failed", "error", err)
		writeError(w, http.StatusInternalServerError, "could not complete the request")
	}
	return true
}

// withLive adds each agent's live status and position. If live state can't
// be read, agents are still returned (as offline) with the error.
func (a *API) withLive(r *http.Request, list []agents.Agent) ([]AgentView, error) {
	views := make([]AgentView, len(list))
	ids := make([]string, 0, len(list))
	for i, ag := range list {
		views[i] = AgentView{Agent: ag, Status: AgentOffline}
		if !ag.Active {
			views[i].Status = AgentDeactivated
			continue
		}
		ids = append(ids, ag.ID)
	}
	if a.locations == nil || len(ids) == 0 {
		return views, nil
	}
	pos, err := a.locations.Positions(r.Context(), callerOf(r).App.ID, ids)
	if err != nil {
		return views, err
	}
	states := map[string]string{}
	if a.riders != nil {
		if states, err = a.riders.StatesOf(r.Context(), ids); err != nil {
			return views, err
		}
	}
	for i := range views {
		p, online := pos[views[i].ID]
		if views[i].Status == AgentDeactivated || !online {
			continue
		}
		views[i].Position = &Point{Lat: p.Lat, Lng: p.Lng}
		switch states[views[i].ID] {
		case AgentOffered:
			views[i].Status = AgentOffered
		case AgentOnJob:
			views[i].Status = AgentOnJob
		default:
			views[i].Status = AgentAvailable
		}
	}
	return views, nil
}
