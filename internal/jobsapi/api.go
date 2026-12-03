// Package jobsapi is the public Jobs API: how a platform's backend asks
// Dispatch Engine to move something from a pickup point to a drop point.
//
//	POST /v1/jobs               create a job (Idempotency-Key header supported)
//	GET  /v1/jobs               recent jobs
//	GET  /v1/jobs/{id}          one job with its timeline
//	POST /v1/jobs/{id}/cancel   cancel (before pickup)
//	GET  /v1/openapi.yaml       this API as an OpenAPI 3.1 document
package jobsapi

import (
	"context"
	_ "embed" // OpenAPI spec
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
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
	store  *jobs.Store
	router Router
	log    *slog.Logger
	area   geo.BBox
}

// New returns the API.
func New(store *jobs.Store, router Router, log *slog.Logger) *API {
	return &API{store: store, router: router, log: log, area: geo.Bengaluru}
}

// Handler returns the routes.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/jobs", a.create)
	mux.HandleFunc("GET /v1/jobs", a.list)
	mux.HandleFunc("GET /v1/jobs/{id}", a.get)
	mux.HandleFunc("POST /v1/jobs/{id}/cancel", a.cancel)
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

// CreateRequest is the body of POST /v1/jobs.
type CreateRequest struct {
	Pickup Point  `json:"pickup"`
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
		ID: j.ID, Status: j.Status, Source: j.Source,
		Pickup: Point{j.Pickup.Lat, j.Pickup.Lng}, Drop: Point{j.Drop.Lat, j.Drop.Lng},
		RegionID: j.RegionID, RiderID: j.RiderID, Attempts: j.Attempts, PickupETAS: j.PickupETAS,
		CreatedAt: j.CreatedAt, AssignedAt: j.AssignedAt, PickedUpAt: j.PickedUpAt, FinishedAt: j.FinishedAt,
	}
	if j.RoutePolyline != "" {
		v.Route = &Route{Polyline: j.RoutePolyline, DistanceM: j.RouteDistanceM, DurationS: j.RouteDurationS}
	}
	return v
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var req CreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	pickup, drop := geo.LatLng{Lat: req.Pickup.Lat, Lng: req.Pickup.Lng}, geo.LatLng{Lat: req.Drop.Lat, Lng: req.Drop.Lng}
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
	job, err := a.store.Get(r.Context(), r.PathValue("id"))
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
	list, err := a.store.RecentJobs(r.Context(), time.Now().Add(-10*time.Minute), limit)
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
