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

// Consumer feeds Kafka records to a handler. Offsets are committed only
// after a batch is fully handled (at-least-once; handlers are idempotent).
type Consumer struct {
	client *kgo.Client
	decode func(*kgo.Record) (Event, error)
	handle func(context.Context, Event) error
	log    *slog.Logger
}

// NewJobEventsConsumer feeds job-events to the partition owner (engine).
// The client must be created with OwnerOptions(engine).
func NewJobEventsConsumer(client *kgo.Client, engine *Engine, log *slog.Logger) *Consumer {
	return &Consumer{client: client, decode: decodeJobEvent, handle: engine.Handle, log: log}
}

// NewRiderEventsConsumer feeds rider-events to the stateless handler.
func NewRiderEventsConsumer(client *kgo.Client, h *RiderEvents, log *slog.Logger) *Consumer {
	return &Consumer{client: client, decode: decodeRiderEvent, handle: h.Handle, log: log}
}

// OwnerOptions are the extra Kafka client settings for the job-events
// consumer group: rebalance callbacks tell the engine which partitions it
// gained or lost, and a short session timeout makes a crashed instance's
// partitions move within ~10 s.
func OwnerOptions(engine *Engine) []kgo.Opt {
	toEngine := func(ev func([]int32) Event) func(context.Context, *kgo.Client, map[string][]int32) {
		return func(ctx context.Context, _ *kgo.Client, parts map[string][]int32) {
			ps := parts[kafka.TopicJobEvents]
			if len(ps) == 0 {
				return
			}
			_ = engine.Handle(ctx, ev(ps))
		}
	}
	return []kgo.Opt{
		kgo.BlockRebalanceOnPoll(),
		kgo.SessionTimeout(10 * time.Second),
		kgo.HeartbeatInterval(time.Second),
		kgo.RebalanceTimeout(10 * time.Second), // see cmd/location: bounds shutdown waits
		kgo.OnPartitionsAssigned(toEngine(func(ps []int32) Event { return PartitionsAssigned{Partitions: ps} })),
		kgo.OnPartitionsRevoked(toEngine(func(ps []int32) Event { return PartitionsRevoked{Partitions: ps} })),
		kgo.OnPartitionsLost(toEngine(func(ps []int32) Event { return PartitionsRevoked{Partitions: ps, Lost: true} })),
	}
}

// Run consumes until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) error {
	// Always re-allow rebalancing on exit, or closing the client hangs
	// (see the location service fix).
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
// A record is never skipped because of them: skipping could lose a job.
func (c *Consumer) handleWithRetry(ctx context.Context, r *kgo.Record) error {
	ev, err := c.decode(r)
	if err != nil {
		c.log.Warn("skipping malformed record", "topic", r.Topic, "offset", r.Offset, "error", err)
		return nil
	}
	if ev == nil {
		return nil
	}
	backoff := 200 * time.Millisecond
	for attempt := 1; ; attempt++ {
		err := c.handle(ctx, ev)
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

func decodeJobEvent(r *kgo.Record) (Event, error) {
	var ev eventsv1.JobEvent
	if err := proto.Unmarshal(r.Value, &ev); err != nil {
		return nil, err
	}
	switch e := ev.GetEvent().(type) {
	case *eventsv1.JobEvent_Created:
		return JobCreated{JobID: e.Created.GetJobId(), Partition: r.Partition}, nil
	case *eventsv1.JobEvent_Cancelled:
		return JobCancelled{JobID: e.Cancelled.GetJobId()}, nil
	case *eventsv1.JobEvent_OfferAnswered:
		a := e.OfferAnswered
		outcome, ok := answerOutcomes[a.GetOutcome()]
		if !ok {
			return nil, fmt.Errorf("unknown offer outcome %v", a.GetOutcome())
		}
		return OfferResolved{JobID: a.GetJobId(), OfferID: a.GetOfferId(), RiderID: a.GetRiderId(), Outcome: outcome}, nil
	}
	return nil, nil
}

func decodeRiderEvent(r *kgo.Record) (Event, error) {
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
	return nil, nil
}

var answerOutcomes = map[eventsv1.JobOfferAnswered_Outcome]jobs.AnswerOutcome{
	eventsv1.JobOfferAnswered_OUTCOME_ASSIGNED: jobs.AnswerAssigned,
	eventsv1.JobOfferAnswered_OUTCOME_DECLINED: jobs.AnswerDeclined,
	eventsv1.JobOfferAnswered_OUTCOME_TOO_LATE: jobs.AnswerTooLate,
}

var tripStages = map[riderv1.TripUpdate_Stage]jobs.TripStage{
	riderv1.TripUpdate_STAGE_ARRIVED_AT_PICKUP: jobs.ArrivedAtPickup,
	riderv1.TripUpdate_STAGE_PICKED_UP:         jobs.PickedUpStage,
	riderv1.TripUpdate_STAGE_DELIVERED:         jobs.DeliveredStage,
}
