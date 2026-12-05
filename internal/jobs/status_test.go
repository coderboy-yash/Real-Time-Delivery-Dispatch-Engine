package jobs

import "testing"

func TestHappyPath(t *testing.T) {
	path := []Status{Searching, Offered, Assigned, AtPickup, PickedUp, Delivered}
	for i := 0; i+1 < len(path); i++ {
		if !CanTransition(path[i], path[i+1]) {
			t.Errorf("%s -> %s should be allowed", path[i], path[i+1])
		}
	}
}

func TestDeclinedOfferGoesBackToSearching(t *testing.T) {
	if !CanTransition(Offered, Searching) {
		t.Error("OFFERED -> SEARCHING (declined/expired) should be allowed")
	}
}

func TestForbiddenTransitions(t *testing.T) {
	forbidden := [][2]Status{
		{Searching, Assigned},  // must be offered and accepted first
		{Offered, PickedUp},    // skipping steps
		{PickedUp, Cancelled},  // the item is already with the rider
		{Delivered, Searching}, // final
		{Cancelled, Searching}, // final
		{Assigned, Searching},  // not a normal transition: only Store.ReleaseRider (rider lost), with a reason
	}
	for _, f := range forbidden {
		if CanTransition(f[0], f[1]) {
			t.Errorf("%s -> %s should be forbidden", f[0], f[1])
		}
	}
}

func TestFinalStatuses(t *testing.T) {
	for _, s := range AllStatuses {
		want := s == Delivered || s == Cancelled || s == Unassigned
		if s.Final() != want {
			t.Errorf("%s.Final() = %v, want %v", s, s.Final(), want)
		}
	}
	if Status("BOGUS").Valid() || Status("BOGUS").Final() {
		t.Error("unknown status must be neither valid nor final")
	}
}

// FuzzTransitions drives random sequences of status changes through the
// state machine and checks its invariants hold for every sequence:
// nothing leaves a final status, and a job can only reach DELIVERED by
// passing through PICKED_UP.
func FuzzTransitions(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5})
	f.Add([]byte{1, 0, 1, 2, 6})
	f.Fuzz(func(t *testing.T, steps []byte) {
		status := Searching
		pickedUp := false
		for _, b := range steps {
			next := AllStatuses[int(b)%len(AllStatuses)]
			if !CanTransition(status, next) {
				continue // refused: status unchanged
			}
			if status.Final() {
				t.Fatalf("left final status %s for %s", status, next)
			}
			if next == PickedUp {
				pickedUp = true
			}
			if next == Delivered && !pickedUp {
				t.Fatal("reached DELIVERED without PICKED_UP")
			}
			status = next
		}
	})
}
