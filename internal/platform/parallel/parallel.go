// Package parallel runs work on several goroutines while keeping items with
// the same key together and in order.
package parallel

import (
	"context"
	"hash/fnv"

	"golang.org/x/sync/errgroup"
)

// ForEachShard splits items into n shards by key and runs fn once per
// non-empty shard, all shards in parallel. Items with the same key always
// land in the same shard, in their original order — so per-key ordering is
// kept while different keys proceed in parallel.
//
// If any fn fails, ctx is cancelled for the others and the first error is
// returned.
func ForEachShard[T any](ctx context.Context, items []T, n int, key func(T) string, fn func(ctx context.Context, shard []T) error) error {
	if n < 1 {
		n = 1
	}
	shards := make([][]T, n)
	for _, item := range items {
		i := shardOf(key(item), n)
		shards[i] = append(shards[i], item)
	}

	g, ctx := errgroup.WithContext(ctx)
	for _, shard := range shards {
		if len(shard) == 0 {
			continue
		}
		g.Go(func() error { return fn(ctx, shard) })
	}
	return g.Wait()
}

func shardOf(key string, n int) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % uint32(n))
}
