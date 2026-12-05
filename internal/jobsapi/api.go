// Package jobsapi is the public API: how a platform's backend asks
// Dispatch Engine to move something from a pickup point to a drop point.
//
// The engine stores no master data: pickup and drop details come with each
// job, and drivers' details inside their tokens (docs/decisions/0010).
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
//	POST /v1/agents/{id}/token       login token for one of YOUR drivers (name, vehicle inside)
//	POST /v1/agents/tokens           tokens for up to 500 drivers
//	GET  /v1/agents                  your drivers online now (+ blocked), live status and position
//	GET  /v1/agents/{id}             one driver's live status
//	POST /v1/agents/{id}/block       block at once (disconnects; no more offers)
//	POST /v1/agents/{id}/unblock     allow again
//	POST /v1/quotes                  how soon could each candidate pickup deliver here? (dark stores)
//	POST /v1/jobs/{id}/tracking      a tracking link for the customer (24 h)
//	GET  /v1/tracking/{token}        PUBLIC: one delivery, as the customer sees it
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
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/conditions"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/ratelimit"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/tracking"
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
	store          *jobs.Store
	apps           *apps.Store
	limiter        *ratelimit.Limiter // nil: no rate limit
	signup         bool               // allow POST /v1/apps without credentials (sandbox)
	agents         *agents.Live       // nil: agent endpoints disabled
	agentSecret    []byte             // signs drivers' login tokens
	locations      *location.Store    // live agent positions
	riders         *dispatch.Riders   // live agent states
	trackingSecret []byte
	trackingPage   string // hosted tracking page; the token goes after "#"
	opsPage        string // hosted live ops map; the token goes after "#"
	legs           legCache
	quoteLegs      ttlCache[pickupLeg]
	routeSlots     chan struct{} // bounds background route fills
	conditions     *conditions.Reader
	quoteTrips     ttlCache[tripTimes]
	router         Router
	matrix         Matrixer // road time matrix for quotes (optional; falls back to estimates)
	log            *slog.Logger
	area           geo.BBox
}

// Options configures the API.
type Options struct {
	Apps           *apps.Store
	Agents         *agents.Live       // live driver details and blocks (enables /v1/agents)
	AgentSecret    []byte             // signs drivers' tokens (default: dev-only secret); the gateway checks them
	Locations      *location.Store    // live agent positions (needed with Agents)
	Riders         *dispatch.Riders   // live agent states (optional)
	TrackingSecret []byte             // signs customer tracking links (default: dev-only secret)
	TrackingPage   string             // hosted tracking page URL (default http://localhost:5173/track.html)
	OpsPage        string             // hosted live ops map URL (default: ops.html next to the tracking page)
	Matrix         Matrixer           // road times for /v1/quotes (Valhalla); optional
	Limiter        *ratelimit.Limiter // per-key rate limit; nil disables it
	AllowSignup    bool               // open sign-up (local sandbox only)
	Conditions     *conditions.Reader // rain/traffic factor on estimates (optional: normal)
}

// New returns the API.
func New(store *jobs.Store, router Router, log *slog.Logger, opts Options) *API {
	if opts.TrackingSecret == nil {
		opts.TrackingSecret = []byte(tracking.DevSecret)
	}
	if opts.AgentSecret == nil {
		opts.AgentSecret = []byte(agents.DevTokenSecret)
	}
	if opts.TrackingPage == "" {
		opts.TrackingPage = "http://localhost:5173/track.html"
	}
	if opts.OpsPage == "" {
		opts.OpsPage = strings.TrimSuffix(opts.TrackingPage, "track.html") + "ops.html"
	}
	return &API{trackingSecret: opts.TrackingSecret, trackingPage: opts.TrackingPage, opsPage: opts.OpsPage, store: store, apps: opts.Apps, limiter: opts.Limiter, signup: opts.AllowSignup,
		agents: opts.Agents, agentSecret: opts.AgentSecret, locations: opts.Locations, riders: opts.Riders,
		router: router, matrix: opts.Matrix, log: log, area: geo.Bengaluru, routeSlots: make(chan struct{}, fillRouteSlots), conditions: opts.Conditions}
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
	a.trackingRoutes(mux)
	a.quoteRoutes(mux)
	a.opsRoutes(mux)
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

// Stop is a pickup or drop point with the platform's details about it. The
// engine keeps them only with the job: name is shown to the customer when
// tracking; ref is the platform's own ID (restaurant, store, address).
type Stop struct {
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
	Name string  `json:"name,omitempty"`
	Ref  string  `json:"ref,omitempty"`
}

// CreateRequest is the body of POST /v1/jobs.
type CreateRequest struct {
	Pickup Stop   `json:"pickup"`
	Drop   Stop   `json:"drop"`
	Source string `json:"source,omitempty"` // api (default) | console | simulator
	// SearchTimeoutS: give up finding a rider after this long (60–1800 s;
	// default 300). Then the job is UNASSIGNED: all riders were busy.
	SearchTimeoutS int `json:"searchTimeoutS,omitempty"`
}

// Route is the road route pickup -> drop.
type Route struct {
	Polyline  string `json:"polyline"` // encoded, precision 6
	DistanceM int    `json:"distanceM"`
	DurationS int    `json:"durationS"`
}

// JobView is a job in API JSON.
type JobView struct {
	ID         string      `json:"id"`
	Status     jobs.Status `json:"status"`
	Source     string      `json:"source"`
	Pickup     Stop        `json:"pickup"`
	Drop       Stop        `json:"drop"`
	RegionID   string      `json:"regionId"`
	Route      *Route      `json:"route,omitempty"`
	RiderID    string      `json:"riderId,omitempty"` // your driver ID
	Attempts   int         `json:"attempts"`
	PickupETAS int         `json:"pickupEtaS,omitempty"`
	// SearchTimeoutS: how long the job may look for a rider before it
	// becomes UNASSIGNED ("all riders busy").
	SearchTimeoutS int            `json:"searchTimeoutS"`
	CreatedAt      time.Time      `json:"createdAt"`
	AssignedAt     *time.Time     `json:"assignedAt,omitempty"`
	PickedUpAt     *time.Time     `json:"pickedUpAt,omitempty"`
	FinishedAt     *time.Time     `json:"finishedAt,omitempty"`
	History        []HistoryEntry `json:"history,omitempty"`
}

// HistoryEntry is one timeline line.
type HistoryEntry struct {
	Status jobs.Status `json:"status"`
	Detail string      `json:"detail"`
	At     time.Time   `json:"at"`
}

// Limits on how long a job may look for a rider.
const (
	defaultSearchTimeoutS = 300
	minSearchTimeoutS     = 60
	maxSearchTimeoutS     = 1800
)

// SearchTimeoutOf is the job's limit on finding a rider, in seconds.
func SearchTimeoutOf(j jobs.Job) int {
	if j.SearchTimeoutS > 0 {
		return j.SearchTimeoutS
	}
	return defaultSearchTimeoutS
}

// View converts a job to its API form.
func View(j jobs.Job) JobView {
	v := JobView{
		ID: j.ID, Status: j.Status, Source: j.Source,
		Pickup:   Stop{Lat: j.Pickup.Lat, Lng: j.Pickup.Lng, Name: j.PickupName, Ref: j.PickupRef},
		Drop:     Stop{Lat: j.Drop.Lat, Lng: j.Drop.Lng, Name: j.DropName, Ref: j.DropRef},
		RegionID: j.RegionID, RiderID: agents.AgentIDOf(j.AppID, j.RiderID), Attempts: j.Attempts, PickupETAS: j.PickupETAS,
		SearchTimeoutS: SearchTimeoutOf(j),
		CreatedAt:      j.CreatedAt, AssignedAt: j.AssignedAt, PickedUpAt: j.PickedUpAt, FinishedAt: j.FinishedAt,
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
	pickup := geo.LatLng{Lat: req.Pickup.Lat, Lng: req.Pickup.Lng}
	if len(req.Pickup.Name)+len(req.Pickup.Ref)+len(req.Drop.Name)+len(req.Drop.Ref) > 400 {
		writeError(w, http.StatusUnprocessableEntity, "pickup/drop name and ref must be short (≤ 400 characters together)")
		return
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
	if req.SearchTimeoutS != 0 && (req.SearchTimeoutS < minSearchTimeoutS || req.SearchTimeoutS > maxSearchTimeoutS) {
		writeError(w, http.StatusUnprocessableEntity, "searchTimeoutS must be 60–1800 seconds (or omitted: 300)")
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
		PickupName:     req.Pickup.Name,
		PickupRef:      req.Pickup.Ref,
		DropName:       req.Drop.Name,
		DropRef:        req.Drop.Ref,
		SearchTimeoutS: req.SearchTimeoutS,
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
	// Checkout never waits on the map: if the road route isn't back quickly
	// the job is created (and dispatched) now and its route filled in after.
	// 150 ms covers an idle router (30–60 ms); under a rush it's skipped.
	ctx, cancel := context.WithTimeout(r.Context(), 150*time.Millisecond)
	route, routeErr := a.router.Route(ctx, pickup, drop, valhalla.CostingMotorcycle)
	cancel()
	if routeErr == nil {
		in.RoutePolyline = route.Shape
		in.RouteDistanceM = int(route.LengthKm * 1000)
		in.RouteDurationS = int(route.DurationS)
	}

	job, created, err := a.store.CreateJob(r.Context(), in)
	if err == nil && created && routeErr != nil {
		go a.fillRoute(job.ID, pickup, drop)
	}
	if err != nil {
		a.log.Error("create job failed", "error", err)
		writeError(w, http.StatusInternalServerError, "could not create job")
		return
	}
	status := http.StatusCreated
	if !created {
		// A retry must be the same request. A reused key with a different
		// pickup or drop is a bug in the caller (two orders, one key):
		// refuse it instead of silently returning the other order's job.
		if !samePlace(job.Pickup, pickup) || !samePlace(job.Drop, drop) {
			writeError(w, http.StatusUnprocessableEntity, "Idempotency-Key was already used for a different job (other pickup or drop)")
			return
		}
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

// samePlace: equal to about a centimetre (coordinates round-trip through float64).
func samePlace(a, b geo.LatLng) bool {
	return math.Abs(a.Lat-b.Lat) < 1e-7 && math.Abs(a.Lng-b.Lng) < 1e-7
}

const fillRouteSlots = 4

// fillRoute adds the road route to a job created without one (routing was
// slow or down at checkout). Best effort: the job is valid without it.
// At most fillRouteSlots run at once, so a burst of orders can't flood the
// router that dispatch also needs for matching.
func (a *API) fillRoute(jobID string, pickup, drop geo.LatLng) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	select {
	case a.routeSlots <- struct{}{}:
		defer func() { <-a.routeSlots }()
	case <-ctx.Done():
		a.log.Warn("route for job skipped: router busy", "job_id", jobID)
		return
	}
	route, err := a.router.Route(ctx, pickup, drop, valhalla.CostingMotorcycle)
	if err != nil {
		a.log.Warn("route for job still unavailable", "job_id", jobID, "error", err)
		return
	}
	if err := a.store.SetRoute(ctx, jobID, route.Shape, int(route.LengthKm*1000), int(route.DurationS)); err != nil {
		a.log.Warn("could not save route", "job_id", jobID, "error", err)
	}
}
