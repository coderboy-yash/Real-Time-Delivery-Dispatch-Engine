package dispatch

import (
	"strings"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

// Real life: a rider accepts, then their phone dies. Before pickup the job
// must go back to searching and reach another rider; after pickup it can't
// (the order is with them), so it is flagged for support.
func TestLostRider(t *testing.T) {
	lostPos := geo.LatLng{Lat: 12.9718, Lng: 77.6413}
	sparePos := geo.LatLng{Lat: 12.9740, Lng: 77.6440}
	router := &fakeRouter{times: map[geo.LatLng]float64{lostPos: 30, sparePos: 200}}
	e := setup(t, router, Options{OfferTTL: time.Minute, Strategy: StrategyGreedy, RiderLostAfter: 20 * time.Millisecond, WatchEvery: time.Hour})
	ev := 0
	eventID := func() string { ev++; return "lost-ev-" + string(rune('a'+ev)) }
	goOffline := func(rider string) {
		t.Helper()
		if err := e.vk.Do(e.ctx, e.vk.B().Zrem().Key(location.KeySeen).Member(rider).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}
	history := func(jobID string) string {
		h, _ := e.store.History(e.ctx, jobID)
		var b strings.Builder
		for _, x := range h {
			b.WriteString(x.Detail + "\n")
		}
		return b.String()
	}

	e.placeRider(t, "lost", lostPos)
	e.placeRider(t, "spare", sparePos)
	job := e.newJob(t, pickup)
	offer := e.openOffer(t, job.ID)
	if offer.RiderID != "lost" {
		t.Fatalf("offered to %s, want lost (fastest)", offer.RiderID)
	}
	e.respond(t, eventID(), offer, true)

	t.Run("lost before pickup: back to searching, offered to another rider", func(t *testing.T) {
		goOffline("lost")
		if err := e.engine.Handle(e.ctx, watchNow{}); err != nil {
			t.Fatal(err)
		}
		next := e.openOffer(t, job.ID)
		if next.RiderID != "spare" {
			t.Fatalf("re-offered to %s, want spare", next.RiderID)
		}
		if !strings.Contains(history(job.ID), "lost went offline") {
			t.Errorf("timeline should say why:\n%s", history(job.ID))
		}
		if e.state(t, "lost") != "" {
			t.Error("the lost rider should be freed (state cleared)")
		}
		e.respond(t, eventID(), next, true)
	})

	t.Run("lost after pickup: flagged once, not reassigned", func(t *testing.T) {
		for _, st := range []jobs.TripStage{jobs.ArrivedAtPickup, jobs.PickedUpStage} {
			if err := e.answer.Handle(e.ctx, TripProgressed{EventID: eventID(), RiderID: "spare", JobID: job.ID, Stage: st}); err != nil {
				t.Fatal(err)
			}
		}
		goOffline("spare")
		for i := 0; i < 2; i++ {
			if err := e.engine.Handle(e.ctx, watchNow{}); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := e.store.Get(e.ctx, job.ID)
		if got.Status != jobs.PickedUp || got.RiderID != "spare" {
			t.Fatalf("after pickup the job stays with its rider: %s %s", got.Status, got.RiderID)
		}
		if n := strings.Count(history(job.ID), "support should contact"); n != 1 {
			t.Errorf("flagged %d times, want once:\n%s", n, history(job.ID))
		}
	})
}

// Real life: the rider's app restarted and lost the trip, or they are stuck.
// They stay online, so the silence check never fires — but long after their
// pickup ETA they still haven't arrived, so the job goes to someone else.
func TestStalledRider(t *testing.T) {
	slowPos := geo.LatLng{Lat: 12.9718, Lng: 77.6413}
	sparePos := geo.LatLng{Lat: 12.9740, Lng: 77.6440}
	router := &fakeRouter{times: map[geo.LatLng]float64{slowPos: 30, sparePos: 200}}
	e := setup(t, router, Options{OfferTTL: 2 * time.Hour, Strategy: StrategyGreedy, RiderLostAfter: 3 * time.Hour, StallAfter: 15 * time.Minute, WatchEvery: time.Hour})

	e.placeRider(t, "slow", slowPos)
	e.placeRider(t, "spare", sparePos)
	job := e.newJob(t, pickup)
	offer := e.openOffer(t, job.ID)
	if offer.RiderID != "slow" {
		t.Fatalf("offered to %s, want slow (fastest)", offer.RiderID)
	}
	e.respond(t, "stall-ev-1", offer, true)

	// Still within ETA + 15 min: nothing happens.
	if err := e.engine.Handle(e.ctx, watchNow{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.store.Get(e.ctx, job.ID); got.RiderID != "slow" {
		t.Fatalf("job moved to %q too early", got.RiderID)
	}

	// 20 minutes later, still not at pickup, still online.
	later := time.Now().Add(20 * time.Minute)
	e.engine.now = func() time.Time { return later }
	if err := e.engine.Handle(e.ctx, watchNow{}); err != nil {
		t.Fatal(err)
	}
	next := e.openOffer(t, job.ID)
	if next.RiderID != "spare" {
		t.Fatalf("re-offered to %s, want spare", next.RiderID)
	}
	h, _ := e.store.History(e.ctx, job.ID)
	var b strings.Builder
	for _, x := range h {
		b.WriteString(x.Detail + "\n")
	}
	if !strings.Contains(b.String(), "has not reached pickup") {
		t.Errorf("timeline should say why:\n%s", b.String())
	}
}

// Real life: the router was saturated, the engine was busy for longer than
// the expiry timer would wait, and the timer's event was dropped. The
// periodic sweep must still expire the offer and move the job on.
func TestLostExpiryTimerIsSwept(t *testing.T) {
	aPos := geo.LatLng{Lat: 12.9718, Lng: 77.6413}
	bPos := geo.LatLng{Lat: 12.9740, Lng: 77.6440}
	router := &fakeRouter{times: map[geo.LatLng]float64{aPos: 30, bPos: 200}}
	// The timer is an hour away, so only the sweep can expire the offer here.
	e := setup(t, router, Options{OfferTTL: time.Hour, Strategy: StrategyGreedy, GiveUpAfter: 24 * time.Hour, WatchEvery: time.Hour})
	e.placeRider(t, "a", aPos)
	e.placeRider(t, "b", bPos)
	job := e.newJob(t, pickup)
	if first := e.openOffer(t, job.ID); first.RiderID != "a" {
		t.Fatalf("offered to %s, want a", first.RiderID)
	}

	later := time.Now().Add(2 * time.Hour)
	e.engine.now = func() time.Time { return later }
	if err := e.engine.Handle(e.ctx, tickNow{}); err != nil {
		t.Fatal(err)
	}
	if next := e.openOffer(t, job.ID); next.RiderID != "b" {
		t.Fatalf("after the sweep the job should be offered to b, got %s", next.RiderID)
	}
}

// A restarted instance must not flag the same job for support again.
func TestSupportFlagSurvivesRestart(t *testing.T) {
	riderPos := geo.LatLng{Lat: 12.9718, Lng: 77.6413}
	e := setup(t, &fakeRouter{times: map[geo.LatLng]float64{riderPos: 30}}, Options{OfferTTL: time.Minute, Strategy: StrategyGreedy, RiderLostAfter: 20 * time.Millisecond, WatchEvery: time.Hour})
	e.placeRider(t, "r", riderPos)
	job := e.newJob(t, pickup)
	e.respond(t, "sf-1", e.openOffer(t, job.ID), true)
	for i, st := range []jobs.TripStage{jobs.ArrivedAtPickup, jobs.PickedUpStage} {
		if err := e.answer.Handle(e.ctx, TripProgressed{EventID: "sf-trip-" + string(rune('a'+i)), RiderID: "r", JobID: job.ID, Stage: st}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.vk.Do(e.ctx, e.vk.B().Zrem().Key(location.KeySeen).Member("r").Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if err := e.engine.Handle(e.ctx, watchNow{}); err != nil {
		t.Fatal(err)
	}
	e.engine.alerted = nil // what a restart loses
	e.engine.lostSince = nil
	if err := e.engine.Handle(e.ctx, watchNow{}); err != nil {
		t.Fatal(err)
	}
	h, _ := e.store.History(e.ctx, job.ID)
	n := 0
	for _, x := range h {
		if strings.Contains(x.Detail, supportMarker) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("flagged %d times across a restart, want 1", n)
	}
}
