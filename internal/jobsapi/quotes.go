package jobsapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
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
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	app := callerOf(r).App.ID
	pickups := make([]geo.LatLng, len(req.Pickups))
	quotes := make([]Quote, len(req.Pickups))
	riderIdx := map[geo.LatLng]int{} // unique rider positions -> matrix row
	var riderPos []geo.LatLng
	near := make([][]int, len(req.Pickups)) // per pickup: rows of its nearby riders
	for i, p := range req.Pickups {
		pickups[i] = geo.LatLng{Lat: p.Lat, Lng: p.Lng}
		quotes[i] = Quote{Ref: p.Ref, Pickup: Point{p.Lat, p.Lng}}
		if !a.area.Contains(pickups[i]) || a.riders == nil {
			continue
		}
		cands, err := a.riders.Nearby(ctx, app, pickups[i], quoteRadiusM, quoteRidersEach, nil)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "rider positions unavailable; retry")
			return
		}
		quotes[i].RidersNearby = len(cands)
		for _, c := range cands {
			row, ok := riderIdx[c.Pos]
			if !ok {
				row = len(riderPos)
				riderIdx[c.Pos] = row
				riderPos = append(riderPos, c.Pos)
			}
			near[i] = append(near[i], row)
		}
	}

	// Road times: riders -> pickups, and pickups -> drop (two matrix calls).
	var toPickup [][]float64
	var errA, errB error
	if len(riderPos) > 0 && a.matrix != nil {
		toPickup, errA = a.matrix.Matrix(ctx, riderPos, pickups, valhalla.CostingMotorcycle)
	}
	var toDrop [][]float64
	if a.matrix != nil {
		toDrop, errB = a.matrix.Matrix(ctx, pickups, []geo.LatLng{drop}, valhalla.CostingMotorcycle)
	}
	estimated := a.matrix == nil || errA != nil || errB != nil

	for i := range quotes {
		q := &quotes[i]
		q.Estimated = estimated
		trip := geo.DistanceMeters(pickups[i], drop) * 1.35 / fallbackSpeedMPS // estimate unless routed
		if errB == nil && toDrop != nil && toDrop[i][0] >= 0 {
			trip = toDrop[i][0]
		}
		q.TripS = int(math.Round(trip))
		best := math.Inf(1)
		for _, row := range near[i] {
			t := -1.0
			if errA == nil && toPickup != nil {
				t = toPickup[row][i]
			}
			if t < 0 {
				t = geo.DistanceMeters(riderPos[row], pickups[i]) * 1.35 / fallbackSpeedMPS
			}
			best = math.Min(best, t)
		}
		if !math.IsInf(best, 1) {
			p, e := int(math.Round(best)), int(math.Round(best+trip))
			q.PickupEtaS, q.EtaS = &p, &e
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
	writeJSON(w, http.StatusOK, map[string]any{"quotes": quotes})
}
