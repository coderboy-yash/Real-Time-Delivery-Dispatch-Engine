package dispatch

import (
	"context"
	"errors"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"

	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
)

// OfferAnswered: a rider accepted or declined an offer.
type OfferAnswered struct {
	EventID, RiderID, OfferID string
	Accepted                  bool
}

// TripProgressed: the assigned rider reached a stage.
type TripProgressed struct {
	EventID, RiderID, JobID string
	Stage                   jobs.TripStage
}

func (OfferAnswered) isEvent()  {}
func (TripProgressed) isEvent() {}

// RiderEvents handles riders' answers and trip progress. It is stateless,
// so it runs on every instance regardless of who owns the job's zone: the
// change is applied in PostgreSQL (conditional updates, exactly once per
// event ID), and the zone's owner is told through the outbox (decision 0007).
type RiderEvents struct {
	store    *jobs.Store
	riders   *Riders
	log      *slog.Logger
	consumer string // processed_events name
	answers  *prometheus.CounterVec
}

// NewRiderEvents returns the handler. consumer names it in processed_events.
func NewRiderEvents(store *jobs.Store, riders *Riders, log *slog.Logger, reg prometheus.Registerer, consumer string) *RiderEvents {
	answers := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "dispatch_offer_answers_total", Help: "Rider answers by outcome.",
	}, []string{"outcome"})
	reg.MustRegister(answers)
	return &RiderEvents{store: store, riders: riders, log: log, consumer: consumer, answers: answers}
}

// Handle applies one rider event.
func (h *RiderEvents) Handle(ctx context.Context, ev Event) error {
	switch ev := ev.(type) {
	case OfferAnswered:
		return h.onAnswer(ctx, ev)
	case TripProgressed:
		return h.onTrip(ctx, ev)
	}
	return nil
}

func (h *RiderEvents) onAnswer(ctx context.Context, ev OfferAnswered) error {
	outcome, offer, err := h.store.AnswerOffer(ctx, h.consumer, ev.EventID, ev.OfferID, ev.RiderID, ev.Accepted)
	if errors.Is(err, jobs.ErrDuplicate) {
		return nil
	}
	if err != nil {
		return err
	}
	switch outcome {
	case jobs.AnswerAssigned:
		h.answers.WithLabelValues("accepted").Inc()
		if err := h.riders.SetState(ctx, ev.RiderID, StateOnJob); err != nil {
			return err
		}
		_ = h.riders.ReleaseLease(ctx, ev.RiderID, offer.JobID)
		sendResult(ctx, h.riders, h.log, ev.RiderID, ev.OfferID, riderv1.OfferResult_OUTCOME_ASSIGNED)
		h.log.Info("job assigned", "job_id", offer.JobID, "rider_id", ev.RiderID, "pickup_eta_s", offer.PickupETAS)
	case jobs.AnswerDeclined:
		h.answers.WithLabelValues("declined").Inc()
		if err := h.riders.SetAvailable(ctx, ev.RiderID); err != nil {
			return err
		}
		_ = h.riders.ReleaseLease(ctx, ev.RiderID, offer.JobID)
	case jobs.AnswerTooLate:
		h.answers.WithLabelValues("too_late").Inc()
		sendResult(ctx, h.riders, h.log, ev.RiderID, ev.OfferID, riderv1.OfferResult_OUTCOME_EXPIRED)
	}
	return nil
}

func (h *RiderEvents) onTrip(ctx context.Context, ev TripProgressed) error {
	job, err := h.store.RecordTrip(ctx, h.consumer, ev.EventID, ev.JobID, ev.RiderID, ev.Stage)
	switch {
	case errors.Is(err, jobs.ErrDuplicate):
		return nil
	case errors.Is(err, jobs.ErrConflict):
		h.log.Warn("trip update refused (wrong status or rider)", "job_id", ev.JobID, "rider_id", ev.RiderID, "stage", ev.Stage)
		return nil
	case err != nil:
		return err
	}
	if job.Status == jobs.Delivered {
		return h.riders.SetAvailable(ctx, ev.RiderID)
	}
	return nil
}
