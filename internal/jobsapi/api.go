// Package jobsapi is the public Jobs API: how a platform's backend asks
// Dispatch Engine to move something from a pickup point to a drop point.
//
// Every /v1 call except sign-up needs the app's SECRET key:
//
//	Authorization: Bearer sk_test_...
//
// Jobs are visible only to the app that created them.
//
//	POST /v1/apps                    register an app (sandbox sign-up); returns its keys ONCE
//	GET  /v1/app                     the calling app and its keys (prefixes only)
//	POST /v1/keys/{id}/revoke        revoke one of the app's keys
//	POST /v1/jobs                    create a job (Idempotency-Key header supported)
//	GET  /v1/jobs                    recent jobs
//	GET  /v1/jobs/{id}               one job with its timeline
//	POST /v1/jobs/{id}/cancel        cancel (before pickup)
//	POST /v1/agents                  add an agent; returns its login token
//	POST /v1/agents/bulk             create or update agents by externalId (≤ 500)
//	GET  /v1/agents                  the app's agents with live status and position
//	GET  /v1/agents/{id}             one agent
//	POST /v1/agents/{id}/token       issue a new login token
//	POST /v1/agents/{id}/deactivate  block at once (disconnects; no more offers)
//	POST /v1/agents/{id}/activate    allow again
//	POST /v1/sites                   add a fixed pickup point (restaurant, store)
//	GET  /v1/sites                   the app's sites with recent job counts
//	GET  /v1/sites/{id}              one site
//	PATCH /v1/sites/{id}             rename, move, archive (active=false)
//	GET  /v1/openapi.yaml            this API as an OpenAPI 3.1 document
package jobsapi

import (
	"context"
	_ "embed" // OpenAPI spec
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/ratelimit"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/sites"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// OpenAPISpec is the machine-readable contract of this API.
//
//go:embed openapi.yaml
var OpenAPISpec []byte

// Router finds the road route pickup -> drop (Valhalla).
type Router interface {
	Route(ctx context.Context, from, to geo.LatLng, costing string) (valhalla.Route, error)
}

// API serves the Jobs API.
type API struct {
	store     *jobs.Store
	apps      *apps.Store
	limiter   *ratelimit.Limiter // nil: no rate limit
	signup    bool               // allow POST /v1/apps without credentials (sandbox)
	agents    *agents.Store
	locations *location.Store  // live agent positions (optional)
	riders    *dispatch.Riders // live agent states (optional)
	sites     *sites.Store
	router    Router
	log       *slog.Logger
	area      geo.BBox
}

// Options configures the API.
type Options struct {
	Apps        *apps.Store
	Agents      *agents.Store
	Locations   *location.Store  // optional: live agent positions
	Riders      *dispatch.Riders // optional: live agent states
	Sites       *sites.Store
	Limiter     *ratelimit.Limiter // per-key rate limit; nil disables it
	AllowSignup bool               // open sign-up (local sandbox only)
}

// New returns the API.
func New(store *jobs.Store, router Router, log *slog.Logger, opts Options) *API {
	return &API{store: store, apps: opts.Apps, limiter: opts.Limiter, signup: opts.AllowSignup,
		agents: opts.Agents, locations: opts.Locations, riders: opts.Riders, sites: opts.Sites,
		router: router, log: log, area: geo.Bengaluru}
}

// Handler returns the routes.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/apps", a.register)
	mux.HandleFunc("GET /v1/app", a.secret(a.whoami))
	mux.HandleFunc("POST /v1/keys/{id}/revoke", a.secret(a.revokeKey))
	mux.HandleFunc("POST /v1/jobs", a.secret(a.create))
	mux.HandleFunc("GET /v1/jobs", a.secret(a.list))
	mux.HandleFunc("GET /v1/jobs/{id}", a.secret(a.get))
	mux.HandleFunc("POST /v1/jobs/{id}/cancel", a.secret(a.cancel))
	if a.agents != nil {
		a.agentRoutes(mux)
	}
	if a.sites != nil {
		a.siteRoutes(mux)
	}
	mux.HandleFunc("GET /v1/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(OpenAPISpec)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	return mux
}

// Point is a lat/lng in API JSON.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// CreateRequest is the body of POST /v1/jobs. The pickup is either a site
// of the app (siteId) or coordinates (pickup) — exactly one of them.
type CreateRequest struct {
	SiteID string `json:"siteId,omitempty"`
	Pickup *Point `json:"pickup,omitempty"`
	Drop   Point  `json:"drop"`
	Source string `json:"source,omitempty"` // api (default) | console | simulator
}

// Route is the road route pickup -> drop.
type Route struct {
	Polyline  string `json:"polyline"` // encoded, precision 6
	DistanceM int    `json:"distanceM"`
	DurationS int    `json:"durationS"`
}

// JobView is a job in API JSON.
type JobView struct {
	ID         string         `json:"id"`
	Status     jobs.Status    `json:"status"`
	SiteID     string         `json:"siteId,omitempty"`
	Source     string         `json:"source"`
	Pickup     Point          `json:"pickup"`
	Drop       Point          `json:"drop"`
	RegionID   string         `json:"regionId"`
	Route      *Route         `json:"route,omitempty"`
	RiderID    string         `json:"riderId,omitempty"`
	Attempts   int            `json:"attempts"`
	PickupETAS int            `json:"pickupEtaS,omitempty"`
	CreatedAt  time.Time      `json:"createdAt"`
	AssignedAt *time.Time     `json:"assignedAt,omitempty"`
	PickedUpAt *time.Time     `json:"pickedUpAt,omitempty"`
	FinishedAt *time.Time     `json:"finishedAt,omitempty"`
	History    []HistoryEntry `json:"history,omitempty"`
}

// HistoryEntry is one timeline line.
type HistoryEntry struct {
	Status jobs.Status `json:"status"`
	Detail string      `json:"detail"`
	At     time.Time   `json:"at"`
}

// View converts a job to its API form.
func View(j jobs.Job) JobView {
	v := JobView{
		ID: j.ID, Status: j.Status, SiteID: j.SiteID, Source: j.Source,
		Pickup: Point{j.Pickup.Lat, j.Pickup.Lng}, Drop: Point{j.Drop.Lat, j.Drop.Lng},
		RegionID: j.RegionID, RiderID: j.RiderID, Attempts: j.Attempts, PickupETAS: j.PickupETAS,
		CreatedAt: j.CreatedAt, AssignedAt: j.AssignedAt, PickedUpAt: j.PickedUpAt, FinishedAt: j.FinishedAt,
	}
	if j.RoutePolyline != "" {
		v.Route = &Route{Polyline: j.RoutePolyline, DistanceM: j.RouteDistanceM, DurationS: j.RouteDurationS}
	}
	return v
}

type callerKey struct{}

func callerOf(r *http.Request) apps.Caller { return r.Context().Value(callerKey{}).(apps.Caller) }

// secret wraps a handler: it requires a valid SECRET key and applies the
// per-key rate limit. The calling app is put in the request context.
func (a *API) secret(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="dispatch-engine"`)
			writeError(w, http.StatusUnauthorized, "missing API key: send Authorization: Bearer sk_...")
			return
		}
		caller, err := a.apps.Authenticate(r.Context(), raw)
		if errors.Is(err, apps.ErrInvalidKey) {
			writeError(w, http.StatusUnauthorized, "invalid or revoked API key")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not check API key")
			return
		}
		if caller.KeyKind != apps.Secret {
			writeError(w, http.StatusForbidden, "this endpoint needs a secret key (sk_...); publishable keys are for browsers")
			return
		}
		if a.limiter != nil {
			allowed, retry, err := a.limiter.Allow(r.Context(), caller.KeyID)
			if err != nil {
				a.log.Warn("rate limiter unavailable; allowing request", "error", err) // fail open: availability over strictness
			} else if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
				writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller)))
	}
}

// register creates an app and returns its keys. The keys are never shown
// again. Open only in the local sandbox (a real deployment would put this
// behind a user account).
func (a *API) register(w http.ResponseWriter, r *http.Request) {
	if !a.signup {
		writeError(w, http.StatusForbidden, "sign-up is disabled")
		return
	}
	var req struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	app, keys, err := a.apps.Create(r.Context(), req.Name, req.Kind)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"app":  app,
		"keys": keys,
		"note": "Store these keys now: they are shown only once.",
	})
}

func (a *API) whoami(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	keys, err := a.apps.Keys(r.Context(), c.App.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list keys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"app": c.App, "keys": keys})
}

func (a *API) revokeKey(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	if r.PathValue("id") == c.KeyID {
		writeError(w, http.StatusConflict, "a key cannot revoke itself; use another secret key")
		return
	}
	switch err := a.apps.Revoke(r.Context(), c.App.ID, r.PathValue("id")); {
	case errors.Is(err, apps.ErrNotFound):
		writeError(w, http.StatusNotFound, "key not found")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not revoke key")
	default:
		writeJSON(w, http.StatusOK, map[string]string{"revoked": r.PathValue("id")})
	}
}

// ownJob loads a job only if it belongs to the caller's app. Another app's
// job is reported as not found, so job IDs leak nothing across apps.
func (a *API) ownJob(r *http.Request) (jobs.Job, error) {
	job, err := a.store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		return jobs.Job{}, err
	}
	if job.AppID != callerOf(r).App.ID {
		return jobs.Job{}, jobs.ErrNotFound
	}
	return job, nil
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var req CreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var pickup geo.LatLng
	switch {
	case (req.SiteID == "") == (req.Pickup == nil):
		writeError(w, http.StatusUnprocessableEntity, "send exactly one of siteId (one of your sites) or pickup (coordinates)")
		return
	case req.Pickup != nil:
		pickup = geo.LatLng{Lat: req.Pickup.Lat, Lng: req.Pickup.Lng}
	case a.sites == nil:
		writeError(w, http.StatusUnprocessableEntity, "sites are not enabled")
		return
	default:
		site, err := a.sites.Get(r.Context(), callerOf(r).App.ID, req.SiteID)
		switch {
		case errors.Is(err, sites.ErrNotFound):
			writeError(w, http.StatusUnprocessableEntity, "siteId is not one of your sites")
			return
		case err != nil:
			writeError(w, http.StatusInternalServerError, "could not load site")
			return
		case !site.Active:
			writeError(w, http.StatusUnprocessableEntity, "site is archived")
			return
		}
		pickup = site.Location
	}
	drop := geo.LatLng{Lat: req.Drop.Lat, Lng: req.Drop.Lng}
	switch {
	case !a.area.Contains(pickup) || !a.area.Contains(drop):
		writeError(w, http.StatusUnprocessableEntity, "pickup and drop must be inside the service area (Bengaluru)")
		return
	case geo.DistanceMeters(pickup, drop) < 200:
		writeError(w, http.StatusUnprocessableEntity, "pickup and drop must be at least 200 m apart")
		return
	}
	source := req.Source
	switch source {
	case "":
		source = "api"
	case "api", "console", "simulator":
	default:
		writeError(w, http.StatusUnprocessableEntity, "source must be api, console or simulator")
		return
	}
	region, err := geo.RegionOf(pickup)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid pickup")
		return
	}

	in := jobs.NewJob{
		AppID:          callerOf(r).App.ID,
		SiteID:         req.SiteID,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
		Source:         source,
		Pickup:         pickup,
		Drop:           drop,
		RegionID:       string(region),
		// Which dispatch instance owns this job: the job-events partition
		// of its zone (docs/decisions/0007).
		Partition: kafka.PartitionFor(kafka.TopicJobEvents, string(region), kafka.JobEventsPartitions),
	}
	// The road route is nice to have (distance, ETA, drawing it on a map),
	// not essential: if Valhalla is down the job is still created.
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	route, err := a.router.Route(ctx, pickup, drop, valhalla.CostingMotorcycle)
	cancel()
	if err != nil {
		a.log.Warn("route for new job failed; creating without route", "error", err)
	} else {
		in.RoutePolyline = route.Shape
		in.RouteDistanceM = int(route.LengthKm * 1000)
		in.RouteDurationS = int(route.DurationS)
	}

	job, created, err := a.store.CreateJob(r.Context(), in)
	if err != nil {
		a.log.Error("create job failed", "error", err)
		writeError(w, http.StatusInternalServerError, "could not create job")
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK // idempotent replay
	}
	writeJSON(w, status, View(job))
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	job, err := a.ownJob(r)
	if errors.Is(err, jobs.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load job")
		return
	}
	view := View(job)
	hist, err := a.store.History(r.Context(), job.ID)
	if err == nil {
		for _, h := range hist {
			view.History = append(view.History, HistoryEntry{Status: h.Status, Detail: h.Detail, At: h.At})
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	list, err := a.store.RecentJobs(r.Context(), callerOf(r).App.ID, time.Now().Add(-10*time.Minute), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list jobs")
		return
	}
	views := make([]JobView, len(list))
	for i, j := range list {
		views[i] = View(j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": views})
}

func (a *API) cancel(w http.ResponseWriter, r *http.Request) {
	if _, err := a.ownJob(r); err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			writeError(w, http.StatusNotFound, "job not found")
		} else {
			writeError(w, http.StatusInternalServerError, "could not load job")
		}
		return
	}
	before, err := a.store.CancelJob(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		writeError(w, http.StatusNotFound, "job not found")
	case errors.Is(err, jobs.ErrConflict):
		writeError(w, http.StatusConflict, "job can no longer be cancelled (status "+string(before.Status)+")")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not cancel job")
	default:
		before.Status = jobs.Cancelled
		writeJSON(w, http.StatusOK, View(before))
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
