package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/events/v1"
	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/jobs"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
)

// Consumer feeds job-events and rider-events from Kafka into the engine.
// Offsets are committed only after the engine has fully handled a batch
// (at-least-once; the engine and the store are idempotent).
type Consumer struct {
	client *kgo.Client
	engine *Engine
	log    *slog.Logger
}

// NewConsumer builds a consumer. client must use kgo.BlockRebalanceOnPoll().
func NewConsumer(client *kgo.Client, engine *Engine, log *slog.Logger) *Consumer {
	return &Consumer{client: client, engine: engine, log: log}
}

// Run consumes until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) error {
	// Always re-allow rebalancing on exit, or closing the client hangs
	// (see docs/decisions/0005 and the location service fix).
	defer c.client.AllowRebalance()
	for {
		fetches := c.client.PollRecords(ctx, 500)
		if ctx.Err() != nil {
			return nil
		}
		if fetches.IsClientClosed() {
			return errors.New("kafka client closed")
		}
		fetches.EachError(func(topic string, p int32, err error) {
			c.log.Warn("fetch error", "topic", topic, "partition", p, "error", err)
		})
		records := fetches.Records()
		for _, r := range records {
			if err := c.handleWithRetry(ctx, r); err != nil {
				return err
			}
		}
		if len(records) > 0 {
			if err := c.client.CommitRecords(ctx, records...); err != nil {
				c.log.Warn("offset commit failed (events will be re-read, harmlessly)", "error", err)
			}
		}
		c.client.AllowRebalance()
	}
}

// handleWithRetry retries transient failures (database or Valkey blips).
// A record is never skipped because of them: skipping would lose a job.
func (c *Consumer) handleWithRetry(ctx context.Context, r *kgo.Record) error {
	ev, err := decode(r)
	if err != nil {
		c.log.Warn("skipping malformed record", "topic", r.Topic, "offset", r.Offset, "error", err)
		return nil
	}
	if ev == nil {
		return nil // an event type dispatch doesn't need
	}
	backoff := 200 * time.Millisecond
	for attempt := 1; ; attempt++ {
		err := c.engine.Handle(ctx, ev)
		if err == nil || ctx.Err() != nil {
			return nil
		}
		if attempt == 10 {
			return fmt.Errorf("dispatch: giving up on %T after %d attempts: %w", ev, attempt, err)
		}
		c.log.Warn("handling event failed, retrying", "event", fmt.Sprintf("%T", ev), "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
			backoff = min(backoff*2, 5*time.Second)
		}
	}
}

func decode(r *kgo.Record) (Event, error) {
	switch r.Topic {
	case kafka.TopicJobEvents:
		var ev eventsv1.JobEvent
		if err := proto.Unmarshal(r.Value, &ev); err != nil {
			return nil, err
		}
		switch e := ev.GetEvent().(type) {
		case *eventsv1.JobEvent_Created:
			return JobCreated{JobID: e.Created.GetJobId()}, nil
		case *eventsv1.JobEvent_Cancelled:
			return JobCancelled{JobID: e.Cancelled.GetJobId()}, nil
		}
	case kafka.TopicRiderEvents:
		var ev eventsv1.RiderEvent
		if err := proto.Unmarshal(r.Value, &ev); err != nil {
			return nil, err
		}
		switch e := ev.GetEvent().(type) {
		case *eventsv1.RiderEvent_OfferAnswered:
			a := e.OfferAnswered
			return OfferAnswered{EventID: a.GetEventId(), RiderID: a.GetRiderId(), OfferID: a.GetOfferId(), Accepted: a.GetAccepted()}, nil
		case *eventsv1.RiderEvent_TripProgressed:
			t := e.TripProgressed
			stage, ok := tripStages[t.GetStage()]
			if !ok {
				return nil, fmt.Errorf("unknown trip stage %v", t.GetStage())
			}
			return TripProgressed{EventID: t.GetEventId(), RiderID: t.GetRiderId(), JobID: t.GetJobId(), Stage: stage}, nil
		}
	}
	return nil, nil
}

var tripStages = map[riderv1.TripUpdate_Stage]jobs.TripStage{
	riderv1.TripUpdate_STAGE_ARRIVED_AT_PICKUP: jobs.ArrivedAtPickup,
	riderv1.TripUpdate_STAGE_PICKED_UP:         jobs.PickedUpStage,
	riderv1.TripUpdate_STAGE_DELIVERED:         jobs.DeliveredStage,
}
