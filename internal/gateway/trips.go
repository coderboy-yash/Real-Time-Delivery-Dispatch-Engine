package gateway

import (
	"context"
	"errors"

	geov1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/geo/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
)

// TripFinder looks up the job a rider is already on, so an app that was
// restarted mid-delivery is told to resume it. nil, nil means no job.
type TripFinder interface {
	ActiveTrip(ctx context.Context, riderID string) (*riderv1.ActiveTrip, error)
}

// StoreTrips reads active trips from the jobs database.
func StoreTrips(s *jobs.Store) TripFinder { return storeTrips{s} }

type storeTrips struct{ s *jobs.Store }

func (t storeTrips) ActiveTrip(ctx context.Context, riderID string) (*riderv1.ActiveTrip, error) {
	j, err := t.s.ActiveFor(ctx, riderID)
	if errors.Is(err, jobs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return TripOf(j), nil
}

// TripOf describes a job as the rider app sees it.
func TripOf(j jobs.Job) *riderv1.ActiveTrip {
	stage := riderv1.TripUpdate_STAGE_UNSPECIFIED
	switch j.Status {
	case jobs.AtPickup:
		stage = riderv1.TripUpdate_STAGE_ARRIVED_AT_PICKUP
	case jobs.PickedUp:
		stage = riderv1.TripUpdate_STAGE_PICKED_UP
	}
	return &riderv1.ActiveTrip{
		JobId:      j.ID,
		Pickup:     &geov1.LatLng{Lat: j.Pickup.Lat, Lng: j.Pickup.Lng},
		Drop:       &geov1.LatLng{Lat: j.Drop.Lat, Lng: j.Drop.Lng},
		Stage:      stage,
		PickupName: j.PickupName,
		DropName:   j.DropName,
	}
}
