package location

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/events/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/parallel"
)

// Applier stores updates (the Valkey Store in production).
type Applier interface {
	Apply(ctx context.Context, updates []Update) ([]Result, error)
}

// ConsumerOptions tunes the consumer.
type ConsumerOptions struct {
	MaxBatch int // records per poll (default 5,000)
	Shards   int // parallel Valkey pipelines per batch (default 8)
	Retries  int // attempts to store a batch before giving up (default 5)
}

// Consumer reads rider-locations from Kafka and stores the newest position
// of each rider.
//
// Loop, per batch:
//
//  1. poll records (rebalances are paused while we work on them),
//  2. decode, skipping anything malformed (a bad message must never block
//     the partition forever),
//  3. coalesce to the newest update per rider,
//  4. write to Valkey in parallel shards (same rider -> same shard),
//  5. commit offsets, then allow rebalancing again.
//
// Offsets are committed only after step 4 succeeds. If the process dies
// before that, the batch is read again after restart: at-least-once.
// Re-applying an update is harmless because the store ignores anything not
// newer than what it has.
type Consumer struct {
	client *kgo.Client
	store  Applier
	log    *slog.Logger
	opts   ConsumerOptions
	m      *consumerMetrics
}

// NewConsumer builds a Consumer. client must be created with
// kgo.BlockRebalanceOnPoll() so step 1–5 run without partitions moving.
func NewConsumer(client *kgo.Client, store Applier, log *slog.Logger, reg prometheus.Registerer, opts ConsumerOptions) *Consumer {
	if opts.MaxBatch == 0 {
		opts.MaxBatch = 5_000
	}
	if opts.Shards == 0 {
		opts.Shards = 8
	}
	if opts.Retries == 0 {
		opts.Retries = 5
	}
	return &Consumer{client: client, store: store, log: log, opts: opts, m: newConsumerMetrics(reg)}
}

// Run consumes until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) error {
	// Every exit path must re-allow rebalancing. Otherwise closing the
	// client (leaving the group) waits forever for a rebalance that our own
	// poll is still blocking — the process hangs on shutdown (bug found
	// when SIGTERM did not stop the service).
	defer c.client.AllowRebalance()
	for {
		fetches := c.client.PollRecords(ctx, c.opts.MaxBatch)
		if ctx.Err() != nil {
			return nil
		}
		if fetches.IsClientClosed() {
			return errors.New("kafka client closed")
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			c.log.Warn("fetch error", "topic", topic, "partition", partition, "error", err)
		})

		if err := c.processBatch(ctx, fetches.Records()); err != nil {
			return err
		}
		c.client.AllowRebalance()
	}
}

func (c *Consumer) processBatch(ctx context.Context, records []*kgo.Record) error {
	if len(records) == 0 {
		return nil
	}
	start := time.Now()
	c.m.consumed.Add(float64(len(records)))

	updates := make([]Update, 0, len(records))
	for _, r := range records {
		u, err := decode(r.Value)
		if err != nil {
			c.m.decodeErrors.Inc()
			c.log.Warn("skipping malformed record", "partition", r.Partition, "offset", r.Offset, "error", err)
			continue
		}
		updates = append(updates, u)
	}

	latest := Coalesce(updates)
	c.m.coalesced.Add(float64(len(updates) - len(latest)))

	if err := c.storeWithRetry(ctx, latest); err != nil {
		return err
	}

	if err := c.client.CommitRecords(ctx, records...); err != nil {
		// Not fatal: the batch will simply be applied again (harmless).
		c.log.Warn("offset commit failed", "error", err)
	}
	c.m.batchSeconds.Observe(time.Since(start).Seconds())
	return nil
}

func (c *Consumer) storeWithRetry(ctx context.Context, updates []Update) error {
	backoff := 100 * time.Millisecond
	var err error
	for attempt := 1; attempt <= c.opts.Retries; attempt++ {
		err = parallel.ForEachShard(ctx, updates, c.opts.Shards,
			func(u Update) string { return u.RiderID },
			func(ctx context.Context, shard []Update) error {
				results, err := c.store.Apply(ctx, shard)
				if err != nil {
					return err
				}
				c.count(results)
				return nil
			})
		if err == nil {
			return nil
		}
		c.log.Warn("store failed, retrying", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return nil // shutting down; uncommitted batch will be re-read
		case <-time.After(backoff):
			backoff *= 2
		}
	}
	return fmt.Errorf("location: store batch after %d attempts: %w", c.opts.Retries, err)
}

func (c *Consumer) count(results []Result) {
	for _, r := range results {
		switch r {
		case Stale:
			c.m.stale.Inc()
		case Applied:
			c.m.applied.Inc()
		case Moved:
			c.m.applied.Inc()
			c.m.moved.Inc()
		}
	}
}

func decode(value []byte) (Update, error) {
	var ev eventsv1.RiderLocationReported
	if err := proto.Unmarshal(value, &ev); err != nil {
		return Update{}, err
	}
	if ev.GetRiderId() == "" || ev.GetRegionId() == "" || ev.GetPosition() == nil ||
		ev.GetRecordedAt() == nil || ev.GetReceivedAt() == nil {
		return Update{}, errors.New("missing required field")
	}
	app := ev.GetAppId()
	if app == "" {
		app = "app_sandbox" // events from before apps existed
	}
	return Update{
		AppID:      app,
		RiderID:    ev.GetRiderId(),
		Lat:        ev.GetPosition().GetLat(),
		Lng:        ev.GetPosition().GetLng(),
		Region:     ev.GetRegionId(),
		RecordedAt: ev.GetRecordedAt().AsTime(),
		ReceivedAt: ev.GetReceivedAt().AsTime(),
	}, nil
}

type consumerMetrics struct {
	consumed, decodeErrors, coalesced, applied, stale, moved prometheus.Counter
	batchSeconds                                             prometheus.Histogram
}

func newConsumerMetrics(reg prometheus.Registerer) *consumerMetrics {
	counter := func(name, help string) prometheus.Counter {
		c := prometheus.NewCounter(prometheus.CounterOpts{Name: name, Help: help})
		reg.MustRegister(c)
		return c
	}
	m := &consumerMetrics{
		consumed:     counter("location_records_consumed_total", "Kafka records read."),
		decodeErrors: counter("location_decode_errors_total", "Malformed records skipped."),
		coalesced:    counter("location_updates_coalesced_total", "Updates skipped because a newer one for the same rider was in the batch."),
		applied:      counter("location_updates_applied_total", "Updates written to Valkey."),
		stale:        counter("location_updates_stale_total", "Updates ignored because Valkey already had a newer one."),
		moved:        counter("location_region_moves_total", "Riders that moved into a new region."),
		batchSeconds: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "location_batch_seconds",
			Help:    "Time to process one batch (decode, coalesce, store, commit).",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 12),
		}),
	}
	reg.MustRegister(m.batchSeconds)
	return m
}
