package jobsapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/tracking"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// Delivery stages as the customer sees them.
const (
	StageSearching  = "searching" // finding a delivery partner
	StageToPickup   = "to_pickup" // partner on the way to the restaurant/store
	StageAtPickup   = "at_pickup" // partner waiting for the order
	StageToDrop     = "to_drop"   // order picked up, on the way to the customer
	StageDelivered  = "delivered"
	StageCancelled  = "cancelled"
	StageUnassigned = "unassigned" // no partner found
)

// TrackingView is what a customer may see of one delivery: no rider ID,
// phone, or anything about other jobs.
type TrackingView struct {
	Stage  string         `json:"stage"`
	Pickup TrackingStop   `json:"pickup"`
	Drop   TrackingStop   `json:"drop"`
	Route  *Route         `json:"route,omitempty"` // pickup -> drop by road
	Rider  *TrackingRider `json:"rider,omitempty"`
	Leg    *TrackingLeg   `json:"leg,omitempty"`  // live road path, rider -> next stop
	EtaS   *int           `json:"etaS,omitempty"` // seconds until delivery (estimate)
	// While finding a rider: how long it has looked, and how long it will
	// before giving up (all riders busy).
	SearchingS     int             `json:"searchingS,omitempty"`
	SearchTimeoutS int             `json:"searchTimeoutS,omitempty"`
	Conditions     string          `json:"conditions,omitempty"` // "rain" | "heavy_rain": estimates are stretched
	Timeline       []TrackingEvent `json:"timeline"`
	ExpiresAt      time.Time       `json:"expiresAt"`
}

// TrackingStop is a pickup or drop point.
type TrackingStop struct {
	Name     string `json:"name,omitempty"`
	Location Point  `json:"location"`
}

// TrackingRider is the partner, as shown to the customer.
type TrackingRider struct {
	FirstName string `json:"firstName"`
	Vehicle   string `json:"vehicle"`
	Position  *Point `json:"position,omitempty"` // while the delivery is under way
}

// TrackingLeg is the partner's road path to the next stop.
type TrackingLeg struct {
	To        string `json:"to"` // pickup | drop
	Polyline  string `json:"polyline"`
	DurationS int    `json:"durationS"`
	DistanceM int    `json:"distanceM"`
}

// TrackingEvent is one milestone.
type TrackingEvent struct {
	Stage string    `json:"stage"`
	At    time.Time `json:"at"`
}

func (a *API) trackingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/jobs/{id}/tracking", a.secret(a.issueTracking))
	mux.HandleFunc("GET /v1/tracking/{token}", a.track) // public: the token is the credential
}

// issueTracking gives the platform a link for its customer.
func (a *API) issueTracking(w http.ResponseWriter, r *http.Request) {
	job, err := a.ownJob(r)
	if errors.Is(err, jobs.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load job")
		return
	}
	now := time.Now()
	token := tracking.Sign(a.trackingSecret, job.AppID, job.ID, tracking.DefaultTTL, now)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"url":       a.trackingPage + "#" + token,
		"expiresAt": now.Add(tracking.DefaultTTL).UTC().Truncate(time.Second),
	})
}

func (a *API) track(w http.ResponseWriter, r *http.Request) {
	claims, err := tracking.Verify(a.trackingSecret, r.PathValue("token"), time.Now())
	if errors.Is(err, tracking.ErrExpired) {
		writeError(w, http.StatusGone, "this tracking link has expired")
		return
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "tracking link not found")
		return
	}
	if a.limiter != nil {
		if ok, retry, err := a.limiter.Allow(r.Context(), "trk:"+claims.JobID); err == nil && !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
	}
	job, err := a.store.Get(r.Context(), claims.JobID)
	if err != nil || job.AppID != claims.AppID {
		writeError(w, http.StatusNotFound, "tracking link not found")
		return
	}
	view := TrackingView{
		Stage:     stageOf(job.Status),
		Pickup:    TrackingStop{Name: job.PickupName, Location: Point{job.Pickup.Lat, job.Pickup.Lng}},
		Drop:      TrackingStop{Location: Point{job.Drop.Lat, job.Drop.Lng}},
		ExpiresAt: time.Unix(claims.Expires, 0).UTC(),
		Timeline:  []TrackingEvent{},
	}
	if job.RoutePolyline != "" {
		view.Route = &Route{Polyline: job.RoutePolyline, DistanceM: job.RouteDistanceM, DurationS: job.RouteDurationS}
	}
	if hist, err := a.store.History(r.Context(), job.ID); err == nil {
		view.Timeline = milestones(hist)
	}
	if c := a.conditions.Get(r.Context()); c.Bad() {
		view.Conditions = c.Mode
	}
	if view.Stage == StageSearching {
		view.SearchingS = int(time.Since(job.CreatedAt).Seconds())
		view.SearchTimeoutS = int(float64(SearchTimeoutOf(job)) * a.conditions.Factor(r.Context()))
	}
	if job.RiderID != "" {
		a.addRider(r.Context(), job, &view)
	}
	writeJSON(w, http.StatusOK, view)
}

// addRider fills in the partner, their live position, the road path to the
// next stop and the delivery ETA.
func (a *API) addRider(ctx context.Context, job jobs.Job, view *TrackingView) {
	// Name and vehicle come from the driver's token (the platform's data),
	// known while the driver is recently online.
	rider := &TrackingRider{}
	if a.agents != nil {
		if info, err := a.agents.Info(ctx, []string{job.RiderID}); err == nil {
			if i, ok := info[job.RiderID]; ok {
				rider.FirstName = strings.Fields(i.Name + " ")[0]
				rider.Vehicle = i.Vehicle
			}
		}
	}
	view.Rider = rider
	var next geo.LatLng
	switch view.Stage {
	case StageToPickup, StageAtPickup:
		next = job.Pickup
	case StageToDrop:
		next = job.Drop
	default:
		return // finished: the partner's position is no longer shared
	}
	if a.locations == nil {
		return
	}
	pos, err := a.locations.Positions(ctx, job.AppID, []string{job.RiderID})
	p, ok := pos[job.RiderID]
	if err != nil || !ok {
		return
	}
	here := geo.LatLng{Lat: p.Lat, Lng: p.Lng}
	rider.Position = &Point{Lat: here.Lat, Lng: here.Lng}

	if view.Stage != StageAtPickup {
		to := map[bool]string{true: "pickup", false: "drop"}[view.Stage == StageToPickup]
		view.Leg = a.legs.get(ctx, a.router, job.ID+"|"+to, here, next, to)
	}
	eta := 0
	switch {
	case view.Leg != nil && view.Stage == StageToPickup:
		eta = view.Leg.DurationS + job.RouteDurationS
	case view.Leg != nil:
		eta = view.Leg.DurationS
	case view.Stage == StageAtPickup:
		eta = job.RouteDurationS
	}
	if eta > 0 {
		eta = int(float64(eta) * a.conditions.Factor(ctx))
		view.EtaS = &eta
	}
}

func stageOf(s jobs.Status) string {
	switch s {
	case jobs.Assigned:
		return StageToPickup
	case jobs.AtPickup:
		return StageAtPickup
	case jobs.PickedUp:
		return StageToDrop
	case jobs.Delivered:
		return StageDelivered
	case jobs.Cancelled:
		return StageCancelled
	case jobs.Unassigned:
		return StageUnassigned
	default: // SEARCHING, OFFERED: the customer just sees "finding a partner"
		return StageSearching
	}
}

// milestones turns the internal timeline (offers, declines, retries) into
// the few steps a customer cares about, each at its first occurrence.
func milestones(hist []jobs.HistoryEntry) []TrackingEvent {
	out := []TrackingEvent{}
	seen := map[string]bool{}
	for _, h := range hist {
		st := stageOf(h.Status)
		if seen[st] {
			continue
		}
		seen[st] = true
		out = append(out, TrackingEvent{Stage: st, At: h.At})
	}
	return out
}

// legCache keeps each delivery's live road leg for a few seconds, so many
// viewers polling the same order cost one routing call, not one each — even
// when they all arrive at the same moment.
type legCache struct{ c ttlCache[*TrackingLeg] }

const legTTL = 3 * time.Second // short: the leg starts where the rider was; viewers still share one call

func (l *legCache) get(_ context.Context, router Router, key string, from, to geo.LatLng, toName string) *TrackingLeg {
	leg, err := l.c.get(key, func() (*TrackingLeg, time.Duration, error) {
		// Not the caller's context: other viewers may be waiting on this call.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		route, err := router.Route(ctx, from, to, valhalla.CostingMotorcycle)
		if err != nil {
			return nil, 0, err
		}
		return &TrackingLeg{To: toName, Polyline: route.Shape, DurationS: int(route.DurationS), DistanceM: int(route.LengthKm * 1000)}, legTTL, nil
	})
	if err != nil {
		return nil // no live leg this time; the map still shows the rider
	}
	return leg
}
