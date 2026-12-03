// Package kafka builds Kafka clients with the project's settings.
package kafka

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Topic names.
const (
	TopicRiderLocations = "rider-locations" // key: rider_id
	TopicJobEvents      = "job-events"      // key: region_id of the pickup
	TopicRiderEvents    = "rider-events"    // key: rider_id
)

// JobEventsPartitions is the partition count of job-events (compose.yaml).
// Dispatch ownership is per partition, and each job stores its partition.
const JobEventsPartitions = 12

// keyPartitioner hashes record keys exactly as the producer does (Kafka's
// murmur2), so a key's partition can be known before anything is sent.
var keyPartitioner = kgo.StickyKeyPartitioner(nil)

// PartitionFor returns the partition a record with this key goes to.
func PartitionFor(topic, key string, partitions int) int32 {
	tp := keyPartitioner.ForTopic(topic)
	return int32(tp.Partition(&kgo.Record{Topic: topic, Key: []byte(key)}, partitions))
}

// Brokers splits a comma-separated broker list ("localhost:19092,...").
func Brokers(s string) []string {
	var out []string
	for _, b := range strings.Split(s, ",") {
		if b = strings.TrimSpace(b); b != "" {
			out = append(out, b)
		}
	}
	return out
}

// NewProducer returns a client tuned for producing.
//
//   - Idempotent producer (franz-go default): the broker drops duplicates
//     caused by the producer's own retries.
//   - acks=all (default): a record counts as written only once stored.
//   - lz4 compression and a 5 ms linger: batch many small GPS messages
//     together for throughput, at a small latency cost.
//   - Bounded buffer: when Kafka can't keep up, Produce blocks instead of
//     using unlimited memory. That pushes back on the caller.
func NewProducer(brokers []string, extra ...kgo.Opt) (*kgo.Client, error) {
	opts := append([]kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.ProducerBatchCompression(kgo.Lz4Compression()),
		kgo.ProducerLinger(5 * time.Millisecond),
		kgo.MaxBufferedRecords(50_000),
	}, extra...)
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka: new producer: %w", err)
	}
	return client, nil
}

// NewConsumer returns a client that joins a consumer group.
//
//   - Cooperative-sticky balancing: when instances join or leave, only the
//     partitions that must move are moved; the rest keep processing.
//   - Auto-commit is off: callers commit offsets only after their work is
//     done, so a crash means "process again" (at-least-once), never "lost".
func NewConsumer(brokers []string, group string, topics []string, extra ...kgo.Opt) (*kgo.Client, error) {
	opts := append([]kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		kgo.Balancers(kgo.CooperativeStickyBalancer()),
		kgo.DisableAutoCommit(),
		kgo.FetchMaxWait(100 * time.Millisecond),
	}, extra...)
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka: new consumer: %w", err)
	}
	return client, nil
}

// Ping checks that at least one broker is reachable.
func Ping(ctx context.Context, client *kgo.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		return fmt.Errorf("kafka: ping: %w", err)
	}
	return nil
}
