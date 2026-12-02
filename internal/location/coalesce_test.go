package location

import (
	"testing"
	"time"
)

func TestCoalesceKeepsNewestPerRider(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	in := []Update{
		{RiderID: "a", Lat: 1, RecordedAt: t0},
		{RiderID: "b", Lat: 10, RecordedAt: t0},
		{RiderID: "a", Lat: 3, RecordedAt: t0.Add(2 * time.Second)},
		{RiderID: "a", Lat: 2, RecordedAt: t0.Add(1 * time.Second)}, // arrived late, older
		{RiderID: "c", Lat: 20, RecordedAt: t0},
	}

	out := Coalesce(in)

	if len(out) != 3 {
		t.Fatalf("got %d updates, want 3 (one per rider)", len(out))
	}
	want := map[string]float64{"a": 3, "b": 10, "c": 20}
	for _, u := range out {
		if u.Lat != want[u.RiderID] {
			t.Errorf("rider %s: kept lat %v, want %v", u.RiderID, u.Lat, want[u.RiderID])
		}
	}
	if out[0].RiderID != "a" || out[1].RiderID != "b" || out[2].RiderID != "c" {
		t.Errorf("order not kept: %v", []string{out[0].RiderID, out[1].RiderID, out[2].RiderID})
	}
}

func TestCoalesceTieGoesToLaterInBatch(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	out := Coalesce([]Update{
		{RiderID: "a", Lat: 1, RecordedAt: t0},
		{RiderID: "a", Lat: 2, RecordedAt: t0},
	})
	if len(out) != 1 || out[0].Lat != 2 {
		t.Fatalf("got %+v, want the later update", out)
	}
}

func TestCoalesceEmpty(t *testing.T) {
	if out := Coalesce(nil); len(out) != 0 {
		t.Fatalf("got %v, want empty", out)
	}
}
