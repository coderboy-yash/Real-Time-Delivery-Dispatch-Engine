package jobsapi

import (
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/tracking"
)

// The live ops view: a platform's staff watch all of the platform's riders
// and live orders on the engine's hosted map, embedded in their admin. The
// platform's server asks for a link with its secret key; the browser only
// ever holds the short-lived, read-only ops token.

// OpsView is what the hosted ops map shows.
type OpsView struct {
	Riders    []AgentView `json:"riders"`
	Orders    []OpsOrder  `json:"orders"` // live ones: needing attention first, then newest
	Counts    OpsCounts   `json:"counts"`
	ExpiresAt time.Time   `json:"expiresAt"`
	// Conditions: "normal", "rain" or "heavy_rain" (estimates stretched).
	Conditions string `json:"conditions"`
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
	StageSince time.Time    `json:"stageSince"`       // when the order entered its current stage
	Alert      string       `json:"alert,omitempty"`  // why staff should look at it (see opsAlert)
	AlertS     int          `json:"alertS,omitempty"` // how far past the expected time, seconds
}

// Alerts on the ops board: orders that need a person to look at them.
const (
	AlertNoRider     = "no_rider"         // still finding a rider
	AlertLatePickup  = "late_to_pickup"   // rider slower to the pickup than estimated
	AlertLongWait    = "long_wait_pickup" // rider waiting at the pickup (order not ready?)
	AlertLateToDrop  = "late_to_customer" // on the way to the customer, slower than the road time
	alertNoRiderS    = 2 * 60
	alertLateS       = 5 * 60 // over the engine's own estimate
	alertLongWaitS   = 10 * 60
	defaultToDropEst = 15 * 60 // when the road route is unknown
)

// opsAlert says whether a live order needs attention, and by how much it is
// over: measured against the engine's own estimates (pickup ETA at
// assignment, road time pickup -> customer), so it needs nothing from the
// platform.
// factor stretches road times in bad conditions (rain); the pickup ETA was
// already stretched when the offer was made.
func opsAlert(j jobs.Job, stage string, now time.Time, factor float64) (alert string, overS int) {
	over := func(since time.Time, expectedS, graceS int) int {
		return int(now.Sub(since).Seconds()) - expectedS - graceS
	}
	switch stage {
	case StageSearching:
		if o := over(j.CreatedAt, 0, alertNoRiderS); o >= 0 {
			return AlertNoRider, int(now.Sub(j.CreatedAt).Seconds())
		}
	case StageToPickup:
		if j.AssignedAt != nil {
			if o := over(*j.AssignedAt, j.PickupETAS, alertLateS); o >= 0 {
				return AlertLatePickup, o + alertLateS
			}
		}
	case StageAtPickup:
		if o := over(j.UpdatedAt, 0, alertLongWaitS); o >= 0 {
			return AlertLongWait, int(now.Sub(j.UpdatedAt).Seconds())
		}
	case StageToDrop:
		if j.PickedUpAt != nil {
			est := int(float64(j.RouteDurationS) * factor)
			if est == 0 {
				est = defaultToDropEst
			}
			if o := over(*j.PickedUpAt, est, alertLateS); o >= 0 {
				return AlertLateToDrop, o + alertLateS
			}
		}
	}
	return "", 0
}

// OpsCounts summarise the board.
type OpsCounts struct {
	RidersFree        int `json:"ridersFree"`
	RidersBusy        int `json:"ridersBusy"` // offered or on a job
	NeedsAttention    int `json:"needsAttention"`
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

	now := time.Now()
	hourAgo := now.Add(-time.Hour)
	cond := a.conditions.Get(ctx)
	view.Conditions = cond.Mode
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
			ID: j.ID, Stage: stage, Ref: j.DropRef, PickupEtaS: j.PickupETAS, CreatedAt: j.CreatedAt, StageSince: j.UpdatedAt,
			Pickup: TrackingStop{Name: j.PickupName, Location: Point{j.Pickup.Lat, j.Pickup.Lng}},
			Drop:   TrackingStop{Name: j.DropName, Location: Point{j.Drop.Lat, j.Drop.Lng}},
		}
		if stage == StageSearching {
			o.StageSince = j.CreatedAt // what matters is how long the customer has waited
		}
		if j.RiderID != "" {
			o.AgentID = agents.AgentIDOf(app, j.RiderID)
		}
		if o.Alert, o.AlertS = opsAlert(j, stage, now, cond.Factor); o.Alert != "" {
			view.Counts.NeedsAttention++
		}
		view.Orders = append(view.Orders, o)
	}
	// Problems first (longest over first), then newest.
	sort.SliceStable(view.Orders, func(i, k int) bool {
		a, b := view.Orders[i], view.Orders[k]
		if (a.Alert != "") != (b.Alert != "") {
			return a.Alert != ""
		}
		if a.Alert != "" && a.AlertS != b.AlertS {
			return a.AlertS > b.AlertS
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
	writeJSON(w, http.StatusOK, view)
}
