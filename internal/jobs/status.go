// Package jobs owns jobs (pickup -> drop), offers to riders, and the rules
// for how a job's status may change. PostgreSQL is the source of truth.
//
// See docs/decisions/0006-job-assignment.md.
package jobs

// Status of a job.
type Status string

// All job statuses.
const (
	Searching  Status = "SEARCHING"  // looking for a rider
	Offered    Status = "OFFERED"    // one rider has an open offer
	Assigned   Status = "ASSIGNED"   // rider accepted, driving to pickup
	AtPickup   Status = "AT_PICKUP"  // rider waiting at pickup
	PickedUp   Status = "PICKED_UP"  // driving to drop
	Delivered  Status = "DELIVERED"  // done
	Cancelled  Status = "CANCELLED"  // cancelled by the platform
	Unassigned Status = "UNASSIGNED" // no rider found in time
)

// transitions lists every allowed status change. Anything not listed is
// refused — the state machine is the single place this is decided.
var transitions = map[Status][]Status{
	Searching: {Offered, Cancelled, Unassigned},
	Offered:   {Assigned, Searching, Cancelled},
	Assigned:  {AtPickup, Cancelled},
	AtPickup:  {PickedUp, Cancelled},
	PickedUp:  {Delivered},
	// Delivered, Cancelled, Unassigned: final, no way out.
}

// CanTransition reports whether a job may move from one status to another.
func CanTransition(from, to Status) bool {
	for _, next := range transitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

// Final reports whether no further change is possible.
func (s Status) Final() bool { return len(transitions[s]) == 0 && s.Valid() }

// RiderBusy reports whether a rider working this job is unavailable for
// other jobs.
func (s Status) RiderBusy() bool { return s == Assigned || s == AtPickup || s == PickedUp }

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case Searching, Offered, Assigned, AtPickup, PickedUp, Delivered, Cancelled, Unassigned:
		return true
	}
	return false
}

// AllStatuses lists every status (for tests and the UI).
var AllStatuses = []Status{Searching, Offered, Assigned, AtPickup, PickedUp, Delivered, Cancelled, Unassigned}
