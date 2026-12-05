package jobsapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

// Dark stores: which of these pickups can deliver to the customer fastest,
// with this app's riders? (No routing in tests: straight-line estimates.)
func TestQuotes(t *testing.T) {
	srv, _, vk := newServerWithValkey(t)
	skA, _ := register(t, srv, "OrderNow")
	skB, _ := register(t, srv, "Another App")
	_, me := call(t, srv, "GET", "/v1/app", skA, nil)
	appA := me["app"].(map[string]any)["id"].(string)
	_, meB := call(t, srv, "GET", "/v1/app", skB, nil)
	appB := meB["app"].(map[string]any)["id"].(string)

	koramangala := map[string]any{"lat": 12.9352, "lng": 77.6245, "ref": "store-kor"}
	hebbal := map[string]any{"lat": 13.0358, "lng": 77.597, "ref": "store-heb"}
	customer := map[string]any{"lat": 12.9300, "lng": 77.6300}

	place := func(app, id string, lat, lng float64) {
		p := geo.LatLng{Lat: lat, Lng: lng}
		region, _ := geo.RegionOf(p)
		now := time.Now()
		if _, err := location.NewStore(vk).Apply(context.Background(), []location.Update{{AppID: app, RiderID: agents.RiderID(app, id),
			Lat: lat, Lng: lng, Region: string(region), RecordedAt: now, ReceivedAt: now}}); err != nil {
			t.Fatal(err)
		}
	}
	place(appA, "rider-at-kor", 12.9356, 77.6250) // stationed at the Koramangala store
	place(appB, "other-at-heb", 13.0360, 77.5972) // another app's rider at Hebbal: not ours

	code, body := call(t, srv, "POST", "/v1/quotes", skA, map[string]any{"drop": customer, "pickups": []any{hebbal, koramangala}})
	if code != http.StatusOK {
		t.Fatalf("quotes: %d %v", code, body)
	}
	qs := body["quotes"].([]any)
	first, second := qs[0].(map[string]any), qs[1].(map[string]any)
	if first["ref"] != "store-kor" || first["deliverable"] != true || first["ridersNearby"] != 1.0 {
		t.Fatalf("fastest should be the store with our rider: %v", first)
	}
	if first["etaS"].(float64) < first["tripS"].(float64) || first["estimated"] != true {
		t.Errorf("eta must include the trip; estimates flagged: %v", first)
	}
	if second["ref"] != "store-heb" || second["deliverable"] != false || second["ridersNearby"] != 0.0 {
		t.Errorf("Hebbal has only another app's rider, so no delivery: %v", second)
	}

	tooMany := make([]any, 11)
	for i := range tooMany {
		tooMany[i] = koramangala
	}
	if code, _ := call(t, srv, "POST", "/v1/quotes", skA, map[string]any{"drop": customer, "pickups": tooMany}); code != http.StatusUnprocessableEntity {
		t.Errorf("11 pickups: %d, want 422", code)
	}
	outside := map[string]any{"lat": 19.07, "lng": 72.87}
	if code, _ := call(t, srv, "POST", "/v1/quotes", skA, map[string]any{"drop": outside, "pickups": []any{koramangala}}); code != http.StatusUnprocessableEntity {
		t.Errorf("drop outside the area: %d, want 422", code)
	}
}
