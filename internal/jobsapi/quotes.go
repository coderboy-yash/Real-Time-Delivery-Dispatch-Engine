package jobsapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

// Matrixer gives road travel times, every source to every target (Valhalla).
type Matrixer interface {
	Matrix(ctx context.Context, sources, targets []geo.LatLng, costing string) ([][]float64, error)
}

const (
	maxQuotePickups  = 10
	quoteRadiusM     = 5000
	quoteRidersEach  = 8
	fallbackSpeedMPS = 6.0 // when routing is unavailable: about 22 km/h through traffic
)

// Quote is how fast one candidate pickup could be delivered to the drop,
// right now, with the app's own riders.
type Quote struct {
	Ref          string `json:"ref,omitempty"`
	Pickup       Point  `json:"pickup"`
	RidersNearby int    `json:"ridersNearby"`         // free riders within 5 km of the pickup
	PickupEtaS   *int   `json:"pickupEtaS,omitempty"` // fastest of them to the pickup, by road
	TripS        int    `json:"tripS"`                // pickup -> drop, by road
	EtaS         *int   `json:"etaS,omitempty"`       // pickupEtaS + tripS: the delivery estimate
	Deliverable  bool   `json:"deliverable"`          // a rider is available and both points are in the service area
	Estimated    bool   `json:"estimated,omitempty"`  // true if road times fell back to straight-line estimates
}

func (a *API) quoteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/quotes", a.secret(a.quote))
}

// quote answers "if I send this order from each of these places, how soon
// could it arrive?" — so a quick-commerce app can pick the dark store that
// delivers fastest and promise a time before the customer orders. Nothing
// is stored; it reads the live rider positions.
func (a *API) quote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Drop    Stop   `json:"drop"`
		Pickups []Stop `json:"pickups"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Pickups) == 0 || len(req.Pickups) > maxQuotePickups {
		writeError(w, http.StatusUnprocessableEntity, "send 1–10 pickups")
		return
	}
	drop := geo.LatLng{Lat: req.Drop.Lat, Lng: req.Drop.Lng}
	if !a.area.Contains(drop) {
		writeError(w, http.StatusUnprocessableEntity, "drop must be inside the service area (Bengaluru)")
		return
	}
	app := callerOf(r).App.ID
	pickups := make([]geo.LatLng, len(req.Pickups))
	for i, p := range req.Pickups {
		pickups[i] = geo.LatLng{Lat: p.Lat, Lng: p.Lng}
	}

	// Two independent parts, computed at the same time and each cached:
	// pickup -> drop road times (stable: minutes), and how soon a free
	// rider reaches each pickup (live: seconds).
	var trips tripTimes
	var tripErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		trips, tripErr = a.tripTimes(pickups, drop)
	}()
	legs := make([]pickupLeg, len(pickups))
	var wg sync.WaitGroup
	var legErr error
	var legMu sync.Mutex
	for i, p := range pickups {
		if !a.area.Contains(p) || a.riders == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			leg, err := a.pickupLeg(app, p)
			legMu.Lock()
			defer legMu.Unlock()
			if err != nil {
				legErr = err
				return
			}
			legs[i] = leg
		}()
	}
	wg.Wait()
	<-done
	if legErr != nil {
		writeError(w, http.StatusServiceUnavailable, "rider positions unavailable; retry")
		return
	}
	if tripErr != nil {
		writeError(w, http.StatusInternalServerError, "could not estimate trips")
		return
	}

	// Rain or jams: road times from map data are too optimistic.
	cond := a.conditions.Get(r.Context())
	quotes := make([]Quote, len(req.Pickups))
	for i, p := range req.Pickups {
		q := &quotes[i]
		*q = Quote{Ref: p.Ref, Pickup: Point{p.Lat, p.Lng}, RidersNearby: legs[i].riders, Estimated: trips.estimated || legs[i].estimated}
		trip, best := trips.s[i]*cond.Factor, legs[i].bestS*cond.Factor
		q.TripS = int(math.Round(trip))
		if legs[i].riders > 0 {
			pe, e := int(math.Round(best)), int(math.Round(best+trip))
			q.PickupEtaS, q.EtaS = &pe, &e
			q.Deliverable = true
		}
	}
	// Fastest deliverable first; the caller's order breaks ties.
	sort.SliceStable(quotes, func(i, j int) bool {
		if quotes[i].Deliverable != quotes[j].Deliverable {
			return quotes[i].Deliverable
		}
		if !quotes[i].Deliverable {
			return false
		}
		return *quotes[i].EtaS < *quotes[j].EtaS
	})
	writeJSON(w, http.StatusOK, map[string]any{"quotes": quotes, "conditions": cond.Mode})
}

// Cache lifetimes for quotes. Rider positions change every few seconds, so
// "how soon can a rider reach this store" is kept briefly; a store-to-door
// road time hardly changes. Fallback estimates are kept only a moment, so
// real road times come back as soon as routing recovers.
const (
	pickupLegTTL = 15 * time.Second
	tripTTL      = 10 * time.Minute
	estimateTTL  = 5 * time.Second
	quoteRouting = 1500 * time.Millisecond // then straight-line estimates
)

type pickupLeg struct {
	riders    int     // free riders of the app within the radius
	bestS     float64 // the fastest one to the pickup, by road (valid if riders > 0)
	estimated bool
}

type tripTimes struct {
	s         []float64 // per pickup: seconds to the drop
	estimated bool
}

// pickupLeg finds the app's free riders near a pickup and how soon the
// fastest could be there. Cached per app and place.
func (a *API) pickupLeg(app string, p geo.LatLng) (pickupLeg, error) {
	return a.quoteLegs.get(app+"|"+cellKey(p.Lat, p.Lng), func() (pickupLeg, time.Duration, error) {
		// Not the caller's context: other quotes may be waiting on this.
		ctx, cancel := context.WithTimeout(context.Background(), quoteRouting)
		defer cancel()
		cands, err := a.riders.Nearby(ctx, app, p, quoteRadiusM, quoteRidersEach, nil)
		if err != nil {
			return pickupLeg{}, 0, err
		}
		leg := pickupLeg{riders: len(cands), bestS: math.Inf(1)}
		if len(cands) == 0 {
			return leg, pickupLegTTL, nil
		}
		from := make([]geo.LatLng, len(cands))
		for i, c := range cands {
			from[i] = c.Pos
		}
		var m [][]float64
		if a.matrix != nil {
			m, err = a.matrix.Matrix(ctx, from, []geo.LatLng{p}, valhalla.CostingMotorcycle)
		}
		leg.estimated = a.matrix == nil || err != nil
		for i, pos := range from {
			t := -1.0
			if !leg.estimated && m[i][0] >= 0 {
				t = m[i][0]
			}
			if t < 0 {
				t = straightLineS(pos, p)
			}
			leg.bestS = math.Min(leg.bestS, t)
		}
		if leg.estimated {
			return leg, estimateTTL, nil
		}
		return leg, pickupLegTTL, nil
	})
}

// tripTimes is the road time from each pickup to the drop: one matrix call,
// cached per set of pickups and the drop's ~110 m area.
func (a *API) tripTimes(pickups []geo.LatLng, drop geo.LatLng) (tripTimes, error) {
	key := areaKey(drop.Lat, drop.Lng)
	for _, p := range pickups {
		key += "|" + cellKey(p.Lat, p.Lng)
	}
	return a.quoteTrips.get(key, func() (tripTimes, time.Duration, error) {
		out := tripTimes{s: make([]float64, len(pickups))}
		var m [][]float64
		var err error
		if a.matrix != nil {
			ctx, cancel := context.WithTimeout(context.Background(), quoteRouting)
			m, err = a.matrix.Matrix(ctx, pickups, []geo.LatLng{drop}, valhalla.CostingMotorcycle)
			cancel()
		}
		out.estimated = a.matrix == nil || err != nil
		for i, p := range pickups {
			out.s[i] = straightLineS(p, drop)
			if !out.estimated && m[i][0] >= 0 {
				out.s[i] = m[i][0]
			}
		}
		if out.estimated {
			return out, estimateTTL, nil
		}
		return out, tripTTL, nil
	})
}

// straightLineS estimates road time from distance when routing is unavailable.
func straightLineS(a, b geo.LatLng) float64 {
	return geo.DistanceMeters(a, b) * 1.35 / fallbackSpeedMPS
}
