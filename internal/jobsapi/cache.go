package jobsapi

import (
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// ttlCache keeps answers that are expensive to compute (road routing) but
// stay good for a while. Concurrent misses for one key share a single
// computation, so a burst of identical requests (100 customers opening the
// same tracking link, 200 shoppers near the same dark store) costs one
// routing call instead of hundreds.
type ttlCache[V any] struct {
	mu    sync.Mutex
	items map[string]ttlEntry[V]
	group singleflight.Group
	max   int // crude bound: when exceeded the cache starts over
}

type ttlEntry[V any] struct {
	v     V
	until time.Time
}

// get returns the cached value for key, or computes it with fn. fn says how
// long its answer stays good (0: don't keep it, e.g. a fallback estimate).
func (c *ttlCache[V]) get(key string, fn func() (V, time.Duration, error)) (V, error) {
	now := time.Now()
	c.mu.Lock()
	if e, ok := c.items[key]; ok && now.Before(e.until) {
		c.mu.Unlock()
		return e.v, nil
	}
	c.mu.Unlock()

	v, err, _ := c.group.Do(key, func() (any, error) {
		v, ttl, err := fn()
		if err != nil || ttl <= 0 {
			return v, err
		}
		c.mu.Lock()
		if c.items == nil || len(c.items) >= c.limit() {
			c.items = make(map[string]ttlEntry[V])
		}
		c.items[key] = ttlEntry[V]{v: v, until: time.Now().Add(ttl)}
		c.mu.Unlock()
		return v, nil
	})
	if err != nil {
		var zero V
		return zero, err
	}
	return v.(V), nil
}

func (c *ttlCache[V]) limit() int {
	if c.max > 0 {
		return c.max
	}
	return 20_000
}

// cellKey rounds a point to a grid of about 11 m (4 decimals), as a cache key
// part: points that close are the same place for routing purposes.
func cellKey(lat, lng float64) string { return fmt.Sprintf("%.4f,%.4f", lat, lng) }

// areaKey rounds a point to about 110 m (3 decimals): close enough for a
// delivery-time quote to a customer's address.
func areaKey(lat, lng float64) string { return fmt.Sprintf("%.3f,%.3f", lat, lng) }
