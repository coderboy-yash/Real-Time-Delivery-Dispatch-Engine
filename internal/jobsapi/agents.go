package jobsapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
)

// Agent statuses in API JSON.
const (
	AgentOffline   = "offline"   // not connected (or silent for 30 s)
	AgentAvailable = "available" // online and free for offers
	AgentOffered   = "offered"   // has an offer to answer
	AgentOnJob     = "on_job"    // doing a delivery
	AgentBlocked   = "blocked"   // blocked by its platform
)

// maxBulkTokens caps one POST /v1/agents/tokens.
const maxBulkTokens = 500

// AgentView is one of the platform's drivers as the engine sees them now.
// The engine keeps no directory: name and vehicle come from the driver's
// token and are known only while they are (recently) online.
type AgentView struct {
	ID           string     `json:"id"` // the platform's own driver ID
	Status       string     `json:"status"`
	Name         string     `json:"name,omitempty"`
	Vehicle      string     `json:"vehicle,omitempty"`
	Position     *Point     `json:"position,omitempty"`
	BlockedUntil *time.Time `json:"blockedUntil,omitempty"`
}

// TokenRequest describes one driver, from the platform's own records.
type TokenRequest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Vehicle string `json:"vehicle"`
}

func (a *API) agentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/agents/{id}/token", a.secret(a.agentToken))
	mux.HandleFunc("POST /v1/agents/tokens", a.secret(a.agentTokens))
	mux.HandleFunc("GET /v1/agents", a.secret(a.listAgents))
	mux.HandleFunc("GET /v1/agents/{id}", a.secret(a.getAgent))
	mux.HandleFunc("POST /v1/agents/{id}/block", a.secret(a.blockAgent))
	mux.HandleFunc("POST /v1/agents/{id}/unblock", a.secret(a.unblockAgent))
}

func tokenTTL(hours int) time.Duration {
	if hours <= 0 {
		return agents.DefaultTokenTTL
	}
	return min(time.Duration(hours)*time.Hour, agents.MaxTokenTTL)
}

// agentToken issues a login token for one of the platform's drivers.
func (a *API) agentToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Vehicle  string `json:"vehicle"`
		TTLHours int    `json:"ttlHours"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	token, exp, err := a.signAgent(callerOf(r).App.ID, TokenRequest{ID: r.PathValue("id"), Name: req.Name, Vehicle: req.Vehicle}, tokenTTL(req.TTLHours))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agentId": r.PathValue("id"), "token": token, "expiresAt": exp})
}

// agentTokens issues tokens for up to 500 drivers at once (e.g. at shift start).
func (a *API) agentTokens(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agents   []TokenRequest `json:"agents"`
		TTLHours int            `json:"ttlHours"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Agents) == 0 || len(req.Agents) > maxBulkTokens {
		writeError(w, http.StatusUnprocessableEntity, "send 1–500 agents per call")
		return
	}
	type issued struct {
		AgentID string `json:"agentId"`
		Token   string `json:"token"`
	}
	out := make([]issued, len(req.Agents))
	var exp time.Time
	for i, ag := range req.Agents {
		token, e, err := a.signAgent(callerOf(r).App.ID, ag, tokenTTL(req.TTLHours))
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "agent "+ag.ID+": "+err.Error())
			return
		}
		out[i], exp = issued{AgentID: ag.ID, Token: token}, e
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": out, "expiresAt": exp})
}

func (a *API) signAgent(appID string, in TokenRequest, ttl time.Duration) (string, time.Time, error) {
	c := agents.Claims{AppID: appID, AgentID: in.ID, Name: in.Name, Vehicle: in.Vehicle}
	if err := agents.Validate(&c); err != nil {
		return "", time.Time{}, err
	}
	now := time.Now()
	return agents.Sign(a.agentSecret, c, ttl, now), now.Add(ttl).UTC().Truncate(time.Second), nil
}

// listAgents shows the platform's drivers who are online now, and those
// it has blocked. Offline drivers are not listed: the engine doesn't know
// them until they connect.
func (a *API) listAgents(w http.ResponseWriter, r *http.Request) {
	app := callerOf(r).App.ID
	riders, err := a.locations.RidersOfApp(r.Context(), app)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list agents")
		return
	}
	ids := make([]string, len(riders))
	for i, rd := range riders {
		ids[i] = rd.ID
	}
	views, err := a.agentViews(r, ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list agents")
		return
	}
	blocked, err := a.agents.Blocked(r.Context(), app)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list blocked agents")
		return
	}
	online := map[string]bool{}
	for _, v := range views {
		online[v.ID] = true
	}
	for id, until := range blocked {
		if !online[id] {
			views = append(views, AgentView{ID: id, Status: AgentBlocked, BlockedUntil: &until})
		}
	}
	sort.Slice(views, func(i, j int) bool { return views[i].ID < views[j].ID })
	counts := map[string]int{}
	for _, v := range views {
		counts[v.Status]++
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": views, "counts": counts})
}

func (a *API) getAgent(w http.ResponseWriter, r *http.Request) {
	views, err := a.agentViews(r, []string{agents.RiderID(callerOf(r).App.ID, r.PathValue("id"))})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load agent")
		return
	}
	writeJSON(w, http.StatusOK, views[0])
}

// agentViews builds the live view of the given rider IDs of the caller's app.
func (a *API) agentViews(r *http.Request, riderIDs []string) ([]AgentView, error) {
	return a.agentViewsFor(r.Context(), callerOf(r).App.ID, riderIDs)
}

// agentViewsFor builds the live view of the given rider IDs of an app.
func (a *API) agentViewsFor(ctx context.Context, app string, riderIDs []string) ([]AgentView, error) {
	pos, err := a.locations.Positions(ctx, app, riderIDs)
	if err != nil {
		return nil, err
	}
	states := map[string]string{}
	if a.riders != nil {
		if states, err = a.riders.StatesOf(ctx, riderIDs); err != nil {
			return nil, err
		}
	}
	info, err := a.agents.Info(ctx, riderIDs)
	if err != nil {
		return nil, err
	}
	blocked, err := a.agents.Blocked(ctx, app)
	if err != nil {
		return nil, err
	}
	views := make([]AgentView, len(riderIDs))
	for i, id := range riderIDs {
		v := AgentView{ID: agents.AgentIDOf(app, id), Status: AgentOffline, Name: info[id].Name, Vehicle: info[id].Vehicle}
		if p, ok := pos[id]; ok {
			v.Position = &Point{Lat: p.Lat, Lng: p.Lng}
			switch states[id] {
			case AgentOffered:
				v.Status = AgentOffered
			case AgentOnJob:
				v.Status = AgentOnJob
			default:
				v.Status = AgentAvailable
			}
		}
		if until, ok := blocked[v.ID]; ok {
			v.Status, v.BlockedUntil = AgentBlocked, &until
		}
		views[i] = v
	}
	return views, nil
}

func (a *API) blockAgent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hours int `json:"hours"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req) // body optional
	id := r.PathValue("id")
	c := agents.Claims{AgentID: id, Name: "x"}
	if err := agents.Validate(&c); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	until, err := a.agents.Block(r.Context(), callerOf(r).App.ID, id, time.Duration(req.Hours)*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not block agent")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": AgentBlocked, "blockedUntil": until.UTC().Truncate(time.Second)})
}

func (a *API) unblockAgent(w http.ResponseWriter, r *http.Request) {
	if err := a.agents.Unblock(r.Context(), callerOf(r).App.ID, r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "could not unblock agent")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "status": "unblocked"})
}
