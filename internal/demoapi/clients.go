package demoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobsapi"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

// Clients is the operator's read-only view of the platforms using the
// engine: what each sends, how it is served, and its live riders. It shows
// only what the engine holds — no restaurants or menus (the engine keeps no
// master data). Local console only: it is not part of the public API.
type Clients struct {
	Pool      *pgxpool.Pool
	Apps      *apps.Store
	Jobs      *jobs.Store
	Locations *location.Store
	Riders    *dispatch.Riders
	Agents    agents.Live
}

// ClientSummary is one platform's row in the clients list.
type ClientSummary struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	CreatedAt     string   `json:"createdAt"`
	RidersOnline  int      `json:"ridersOnline"`
	ActiveJobs    int      `json:"activeJobs"`
	Jobs24h       int      `json:"jobs24h"`
	Delivered24h  int      `json:"delivered24h"`
	Failed24h     int      `json:"failed24h"` // cancelled or no rider found
	AvgAssignS1h  *float64 `json:"avgAssignS1h"`
	LastJobMinAgo *float64 `json:"lastJobMinAgo"`
}

// ClientRider is one live rider of a platform.
type ClientRider struct {
	ID      string  `json:"id"` // the platform's own agent ID
	Name    string  `json:"name,omitempty"`
	Vehicle string  `json:"vehicle,omitempty"`
	Status  string  `json:"status"` // available | offered | on_job
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
}

// ClientDetail is one platform's page.
type ClientDetail struct {
	Client ClientSummary     `json:"client"`
	Keys   []apps.KeyInfo    `json:"keys"`
	Riders []ClientRider     `json:"riders"`
	Jobs   []jobsapi.JobView `json:"jobs"`
}

const clientSummarySQL = `
SELECT a.id, a.name, a.kind, a.created_at,
  count(j.id) FILTER (WHERE j.status IN ('SEARCHING','OFFERED','ASSIGNED','AT_PICKUP','PICKED_UP')),
  count(j.id) FILTER (WHERE j.created_at > now() - interval '24 hours'),
  count(j.id) FILTER (WHERE j.status = 'DELIVERED' AND j.created_at > now() - interval '24 hours'),
  count(j.id) FILTER (WHERE j.status IN ('CANCELLED','UNASSIGNED') AND j.created_at > now() - interval '24 hours'),
  avg(extract(epoch FROM j.assigned_at - j.created_at)) FILTER (WHERE j.assigned_at IS NOT NULL AND j.created_at > now() - interval '1 hour'),
  extract(epoch FROM now() - max(j.created_at)) / 60
FROM apps a LEFT JOIN jobs j ON j.app_id = a.id
WHERE ($1 = '' OR a.id = $1)
GROUP BY a.id
ORDER BY count(j.id) FILTER (WHERE j.created_at > now() - interval '24 hours') DESC, a.created_at`

func (c *Clients) summaries(ctx context.Context, id string) ([]ClientSummary, error) {
	rows, err := c.Pool.Query(ctx, clientSummarySQL, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ClientSummary, error) {
		var s ClientSummary
		var created time.Time
		err := r.Scan(&s.ID, &s.Name, &s.Kind, &created, &s.ActiveJobs, &s.Jobs24h, &s.Delivered24h, &s.Failed24h, &s.AvgAssignS1h, &s.LastJobMinAgo)
		s.CreatedAt = created.Format(time.RFC3339)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	all, err := c.Locations.AllRiders(ctx)
	if err != nil {
		return nil, err
	}
	online := map[string]int{}
	for _, r := range all {
		online[r.AppID]++
	}
	for i := range out {
		out[i].RidersOnline = online[out[i].ID]
	}
	return out, nil
}

func (c *Clients) detail(ctx context.Context, id string) (ClientDetail, error) {
	sums, err := c.summaries(ctx, id)
	if err != nil {
		return ClientDetail{}, err
	}
	if len(sums) == 0 {
		return ClientDetail{}, jobs.ErrNotFound
	}
	d := ClientDetail{Client: sums[0], Riders: []ClientRider{}, Jobs: []jobsapi.JobView{}}
	if d.Keys, err = c.Apps.Keys(ctx, id); err != nil {
		return d, err
	}
	riders, err := c.Locations.RidersOfApp(ctx, id)
	if err != nil {
		return d, err
	}
	ids := make([]string, len(riders))
	for i, r := range riders {
		ids[i] = r.ID
	}
	states, err := c.Riders.StatesOf(ctx, ids)
	if err != nil {
		return d, err
	}
	info, err := c.Agents.Info(ctx, ids)
	if err != nil {
		return d, err
	}
	for _, r := range riders {
		st := states[r.ID]
		if st == "" {
			st = "available"
		}
		d.Riders = append(d.Riders, ClientRider{
			ID: strings.TrimPrefix(r.ID, id+"/"), Name: info[r.ID].Name, Vehicle: info[r.ID].Vehicle,
			Status: st, Lat: r.Lat, Lng: r.Lng,
		})
	}
	sort.Slice(d.Riders, func(i, j int) bool { return d.Riders[i].ID < d.Riders[j].ID })
	recent, err := c.Jobs.RecentJobs(ctx, id, time.Now().Add(-24*time.Hour), 100)
	if err != nil {
		return d, err
	}
	for _, j := range recent {
		d.Jobs = append(d.Jobs, jobsapi.View(j))
	}
	return d, nil
}

func (s *Server) handleClients(w http.ResponseWriter, r *http.Request) {
	if s.clients == nil {
		http.Error(w, "clients view not configured", http.StatusServiceUnavailable)
		return
	}
	list, err := s.clients.summaries(r.Context(), "")
	if err != nil {
		s.log.Warn("list clients failed", "error", err)
		http.Error(w, "could not list clients", http.StatusInternalServerError)
		return
	}
	writeJSONOK(w, map[string]any{"clients": list})
}

func (s *Server) handleClient(w http.ResponseWriter, r *http.Request) {
	if s.clients == nil {
		http.Error(w, "clients view not configured", http.StatusServiceUnavailable)
		return
	}
	d, err := s.clients.detail(r.Context(), r.PathValue("id"))
	if errors.Is(err, jobs.ErrNotFound) {
		http.Error(w, "no such client", http.StatusNotFound)
		return
	}
	if err != nil {
		s.log.Warn("load client failed", "error", err)
		http.Error(w, "could not load client", http.StatusInternalServerError)
		return
	}
	writeJSONOK(w, d)
}

// handleClientJob returns one of a client's jobs with its timeline.
func (s *Server) handleClientJob(w http.ResponseWriter, r *http.Request) {
	if s.clients == nil {
		http.Error(w, "clients view not configured", http.StatusServiceUnavailable)
		return
	}
	ctx := r.Context()
	job, err := s.clients.Jobs.Get(ctx, r.PathValue("job"))
	if errors.Is(err, jobs.ErrNotFound) || (err == nil && job.AppID != r.PathValue("id")) {
		http.Error(w, "no such job", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "could not load job", http.StatusInternalServerError)
		return
	}
	view := jobsapi.View(job)
	hist, err := s.clients.Jobs.History(ctx, job.ID)
	if err == nil {
		for _, h := range hist {
			view.History = append(view.History, jobsapi.HistoryEntry{Status: h.Status, Detail: h.Detail, At: h.At})
		}
	}
	writeJSONOK(w, view)
}

func writeJSONOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
