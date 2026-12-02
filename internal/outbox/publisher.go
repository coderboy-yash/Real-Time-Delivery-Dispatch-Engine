// Package outbox publishes events saved in the outbox table to Kafka.
//
// The transactional outbox pattern: a service writes its change AND the
// event describing it in one database transaction (so the event can never
// be lost, and never sent for a change that rolled back). This publisher
// then moves outbox rows to Kafka.
//
// If the publisher crashes after Kafka accepted a batch but before marking
// it published, the batch is sent again on restart — at-least-once.
// Consumers are idempotent (event IDs), so a repeat is harmless.
package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Publisher moves outbox rows to Kafka.
type Publisher struct {
	pool      *pgxpool.Pool
	client    *kgo.Client
	log       *slog.Logger
	batch     int
	idle      time.Duration
	published prometheus.Counter
	failures  prometheus.Counter
}

// New returns a publisher. It polls every `idle` when there is nothing to
// send, and immediately again while there is a backlog.
func New(pool *pgxpool.Pool, client *kgo.Client, log *slog.Logger, reg prometheus.Registerer, idle time.Duration) *Publisher {
	p := &Publisher{
		pool: pool, client: client, log: log, batch: 200, idle: idle,
		published: prometheus.NewCounter(prometheus.CounterOpts{Name: "outbox_published_total", Help: "Outbox events sent to Kafka."}),
		failures:  prometheus.NewCounter(prometheus.CounterOpts{Name: "outbox_failures_total", Help: "Failed publish attempts (retried)."}),
	}
	reg.MustRegister(p.published, p.failures)
	return p
}

// Run publishes until ctx is cancelled.
func (p *Publisher) Run(ctx context.Context) error {
	backoff := p.idle
	for {
		n, err := p.publishBatch(ctx)
		if ctx.Err() != nil {
			return nil
		}
		wait := p.idle
		switch {
		case err != nil:
			p.failures.Inc()
			p.log.Warn("outbox publish failed, will retry", "error", err)
			backoff = min(backoff*2, 5*time.Second)
			wait = backoff
		case n == p.batch:
			backoff = p.idle
			continue // backlog: go again right away
		default:
			backoff = p.idle
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

// publishBatch sends up to p.batch unpublished rows, oldest first, and marks
// them published — all inside one transaction holding row locks.
// FOR UPDATE SKIP LOCKED lets several publishers run without sending the
// same row twice at the same time.
func (p *Publisher) publishBatch(ctx context.Context) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, topic, key, payload FROM outbox
			WHERE published_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, p.batch)
		if err != nil {
			return err
		}
		var ids []int64
		var records []*kgo.Record
		for rows.Next() {
			var id int64
			var topic, key string
			var payload []byte
			if err := rows.Scan(&id, &topic, &key, &payload); err != nil {
				return err
			}
			ids = append(ids, id)
			records = append(records, &kgo.Record{Topic: topic, Key: []byte(key), Value: payload})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(records) == 0 {
			return nil
		}
		if err := p.client.ProduceSync(ctx, records...).FirstErr(); err != nil {
			return fmt.Errorf("produce: %w", err) // rollback: rows stay unpublished
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = ANY($1)`, ids); err != nil {
			return err
		}
		n = len(records)
		p.published.Add(float64(n))
		return nil
	})
	return n, err
}
