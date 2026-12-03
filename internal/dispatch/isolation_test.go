package dispatch

import (
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// Apps share the engine but never each other's riders: a job is offered only
// to riders of the app that created it, however close another app's rider is.
// A deactivated agent gets no offers even while still on the map.
func TestTenantIsolation(t *testing.T) {
	var (
		atPickup = geo.LatLng{Lat: 12.9718, Lng: 77.6413} // ~30 m from the pickup
		fartherA = geo.LatLng{Lat: 12.9780, Lng: 77.6470} // ~1 km away
	)
	router := &fakeRouter{times: map[geo.LatLng]float64{atPickup: 30, fartherA: 400}}
	e := setup(t, router, Options{OfferTTL: time.Minute, Strategy: StrategyGreedy})

	other, _, err := apps.NewStore(e.pool).Create(e.ctx, "Other Platform", "delivery")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("another app's nearer rider is never offered the job", func(t *testing.T) {
		e.placeRiderOf(t, other.ID, "agt_other_near", atPickup)
		e.placeRider(t, "agt_sandbox_far", fartherA)

		job := e.newJob(t, pickup)
		if offer := e.openOffer(t, job.ID); offer.RiderID != "agt_sandbox_far" {
			t.Fatalf("sandbox job offered to %s, want its own rider agt_sandbox_far", offer.RiderID)
		}
	})

	t.Run("the other app's job goes to its own rider", func(t *testing.T) {
		job := e.newJobOf(t, other.ID, pickup)
		if offer := e.openOffer(t, job.ID); offer.RiderID != "agt_other_near" {
			t.Fatalf("other app's job offered to %s, want agt_other_near", offer.RiderID)
		}
	})

	t.Run("a deactivated agent gets no offers", func(t *testing.T) {
		e.placeRider(t, "agt_sandbox_off", atPickup)
		if err := e.vk.Do(e.ctx, e.vk.B().Sadd().Key(agents.KeyInactive).Member("agt_sandbox_off").Build()).Error(); err != nil {
			t.Fatal(err)
		}
		// agt_sandbox_far is busy with the first job's offer; the only free
		// sandbox rider left is the deactivated one, so nobody is offered.
		job := e.newJob(t, pickup)
		offers, err := e.store.PendingOffers(e.ctx, allPartitions)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range offers {
			if o.JobID == job.ID {
				t.Fatalf("job offered to %s; the only free rider is deactivated", o.RiderID)
			}
		}
	})
}
