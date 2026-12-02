package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/events/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
)

// KafkaPublisher publishes location events to the rider-locations topic,
// keyed by rider ID so one rider's updates stay in order.
type KafkaPublisher struct {
	client *kgo.Client
	log    *slog.Logger
	failed prometheus.Counter
}

// NewKafkaPublisher wraps a producer client.
func NewKafkaPublisher(client *kgo.Client, log *slog.Logger, reg prometheus.Registerer) *KafkaPublisher {
	failed := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "gateway_kafka_produce_failed_total",
		Help: "Location events Kafka did not accept after retries.",
	})
	reg.MustRegister(failed)
	return &KafkaPublisher{client: client, log: log, failed: failed}
}

// recordTimeout is how long one accepted event may wait in the producer
// (for buffer space, or for Kafka) before it is given up and counted.
const recordTimeout = 10 * time.Second

// PublishLocation hands the event to the producer and returns without
// waiting for Kafka. The producer batches and retries in the background;
// a final failure is counted and logged in the callback.
//
// It blocks only when the producer's buffer is full — that is the
// backpressure that slows a rider stream down when Kafka can't keep up.
//
// The record's lifetime is deliberately NOT tied to the rider's stream:
// franz-go fails a buffered record when its context is cancelled, so using
// the stream context would throw away updates we already accepted whenever
// a rider disconnects (found while load testing). Instead each record gets
// its own deadline, detached from the stream.
func (p *KafkaPublisher) PublishLocation(ctx context.Context, ev *eventsv1.RiderLocationReported) error {
	value, err := proto.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal location event: %w", err)
	}
	record := &kgo.Record{
		Topic: kafka.TopicRiderLocations,
		Key:   []byte(ev.GetRiderId()),
		Value: value,
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	p.client.Produce(recordCtx, record, func(r *kgo.Record, err error) {
		cancel()
		if err != nil {
			p.failed.Inc()
			p.log.Warn("kafka produce failed", "rider_id", string(r.Key), "error", err)
		}
	})
	return nil
}

// PublishRiderEvent publishes an offer answer or trip progress to
// rider-events, keyed by rider (one rider's events stay in order). Same
// delivery rules as PublishLocation.
func (p *KafkaPublisher) PublishRiderEvent(ctx context.Context, riderID string, ev *eventsv1.RiderEvent) error {
	value, err := proto.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal rider event: %w", err)
	}
	record := &kgo.Record{Topic: kafka.TopicRiderEvents, Key: []byte(riderID), Value: value}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	p.client.Produce(recordCtx, record, func(r *kgo.Record, err error) {
		cancel()
		if err != nil {
			p.failed.Inc()
			p.log.Warn("kafka produce failed", "topic", r.Topic, "rider_id", string(r.Key), "error", err)
		}
	})
	return nil
}

// Flush waits for buffered events to be delivered (call on shutdown).
func (p *KafkaPublisher) Flush(ctx context.Context) error {
	return p.client.Flush(ctx)
}
