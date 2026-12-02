package parallel

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

type item struct {
	key string
	seq int
}

func TestForEachShardKeepsKeysTogetherAndInOrder(t *testing.T) {
	var items []item
	for seq := 0; seq < 50; seq++ {
		for k := 0; k < 20; k++ {
			items = append(items, item{key: fmt.Sprintf("rider-%d", k), seq: seq})
		}
	}

	var mu sync.Mutex
	shardOfKey := map[string]int{}
	lastSeq := map[string]int{}
	shardID := 0

	err := ForEachShard(context.Background(), items, 4, func(i item) string { return i.key },
		func(_ context.Context, shard []item) error {
			mu.Lock()
			defer mu.Unlock()
			id := shardID
			shardID++
			for _, it := range shard {
				if prev, seen := shardOfKey[it.key]; seen && prev != id {
					t.Errorf("key %s split across shards", it.key)
				}
				shardOfKey[it.key] = id
				if last, seen := lastSeq[it.key]; seen && it.seq <= last {
					t.Errorf("key %s out of order: %d after %d", it.key, it.seq, last)
				}
				lastSeq[it.key] = it.seq
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(lastSeq) != 20 {
		t.Errorf("processed %d keys, want 20", len(lastSeq))
	}
}

func TestForEachShardReturnsFirstError(t *testing.T) {
	boom := errors.New("valkey down")
	items := []item{{key: "a"}, {key: "b"}, {key: "c"}}

	err := ForEachShard(context.Background(), items, 3, func(i item) string { return i.key },
		func(context.Context, []item) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want %v", err, boom)
	}
}
