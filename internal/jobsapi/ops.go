package jobsapi

import (
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/tracking"
)

// The live ops view: a platform's staff watch all of the platform's riders
// and live orders on the engine's hosted map, embedded in their admin. The
// platform's server asks for a link with its secret key; the browser only
// ever holds the short-lived, read-only ops token.

// OpsView is what the hosted ops map shows.
type OpsView struct {
	Riders    []AgentView `json:"riders"`
	Orders    []OpsOrder  `json:"orders"` // live ones, newest first
	Counts    OpsCounts   `json:"counts"`
	ExpiresAt time.Time   `json:"expiresAt"`
}

// OpsOrder is one live order on the ops map.
type OpsOrder struct {
	ID         string       `json:"id"`
	Stage      string       `json:"stage"` // as on the tracking page: searching, to_pickup, at_pickup, to_drop
	Pickup     TrackingStop `json:"pickup"`
	Drop       TrackingStop `json:"drop"`
	Ref        string       `json:"ref,omitempty"`     // the platform's order reference
	AgentID    string       `json:"agentId,omitempty"` // the platform's own driver ID
	PickupEtaS int          `json:"pickupEtaS,omitempty"`
	CreatedAt  time.Time    `json:"createdAt"`
}

// OpsCounts summarise the board.
type OpsCounts struct {
	RidersFree        int `json:"ridersFree"`
	RidersBusy        int `json:"ridersBusy"` // offered or on a job
	FindingRider      int `json:"findingRider"`
	OnTheWay          int `json:"onTheWay"` // to pickup, at pickup or to drop
	DeliveredLastHour int `json:"deliveredLastHour"`
	FailedLastHour    int `json:"failedLastHour"` // cancelled or no rider found
}

func (a *API) opsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/ops/link", a.secret(a.issueOps))
	mux.HandleFunc("GET /v1/ops/{token}", a.ops) // public: the token is the credential
}

func (a *API) issueOps(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	token := tracking.SignOps(a.trackingSecret, callerOf(r).App.ID, tracking.OpsTTL, now)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"url":       a.opsPage + "#" + token,
		"expiresAt": now.Add(tracking.OpsTTL).UTC().Truncate(time.Second),
	})
}

func (a *API) ops(w http.ResponseWriter, r *http.Request) {
	claims, err := tracking.VerifyOps(a.trackingSecret, r.PathValue("token"), time.Now())
	if errors.Is(err, tracking.ErrExpired) {
		writeError(w, http.StatusGone, "this ops link has expired; reopen it from your admin")
		return
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "ops link not found")
		return
	}
	app := claims.AppID
	if a.limiter != nil {
		if ok, retry, err := a.limiter.Allow(r.Context(), "ops:"+app); err == nil && !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
	}
	ctx := r.Context()
	view := OpsView{Riders: []AgentView{}, Orders: []OpsOrder{}, ExpiresAt: time.Unix(claims.Expires, 0).UTC()}

	if a.locations != nil && a.agents != nil {
		online, err := a.locations.RidersOfApp(ctx, app)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "rider positions unavailable; retry")
			return
		}
		ids := make([]string, len(online))
		for i, rd := range online {
			ids[i] = rd.ID
		}
		if view.Riders, err = a.agentViewsFor(ctx, app, ids); err != nil {
			writeError(w, http.StatusServiceUnavailable, "rider details unavailable; retry")
			return
		}
		sort.Slice(view.Riders, func(i, j int) bool { return view.Riders[i].ID < view.Riders[j].ID })
		for _, v := range view.Riders {
			switch v.Status {
			case AgentAvailable:
				view.Counts.RidersFree++
			case AgentOffered, AgentOnJob:
				view.Counts.RidersBusy++
			}
		}
	}

	hourAgo := time.Now().Add(-time.Hour)
	recent, err := a.store.RecentJobs(ctx, app, hourAgo, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load orders")
		return
	}
	for _, j := range recent {
		stage := stageOf(j.Status)
		switch stage {
		case StageDelivered:
			if j.FinishedAt != nil && j.FinishedAt.After(hourAgo) {
				view.Counts.DeliveredLastHour++
			}
			continue
		case StageCancelled, StageUnassigned:
			if j.FinishedAt != nil && j.FinishedAt.After(hourAgo) {
				view.Counts.FailedLastHour++
			}
			continue
		case StageSearching:
			view.Counts.FindingRider++
		default:
			view.Counts.OnTheWay++
		}
		o := OpsOrder{
			ID: j.ID, Stage: stage, Ref: j.DropRef, PickupEtaS: j.PickupETAS, CreatedAt: j.CreatedAt,
			Pickup: TrackingStop{Name: j.PickupName, Location: Point{j.Pickup.Lat, j.Pickup.Lng}},
			Drop:   TrackingStop{Name: j.DropName, Location: Point{j.Drop.Lat, j.Drop.Lng}},
		}
		if j.RiderID != "" {
			o.AgentID = agents.AgentIDOf(app, j.RiderID)
		}
		view.Orders = append(view.Orders, o)
	}
	writeJSON(w, http.StatusOK, view)
}
