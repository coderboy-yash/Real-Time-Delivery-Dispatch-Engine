// Package ratelimit is a distributed token-bucket rate limiter in Valkey.
//
// Each API key has a bucket of `burst` tokens that refills at `rate` per
// second; a request takes one token or is refused. The bucket lives in
// Valkey and is updated by one atomic Lua script, so the limit holds across
// every instance of the API — a client can't get N times the limit by
// spreading requests over N servers. (A rider's GPS stream, by contrast,
// always sits on one gateway, so it uses a cheaper in-memory limiter.)
package ratelimit

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

// bucketScript refills the bucket for the time elapsed since it was last
// touched, then takes one token if available. Returns {allowed, retry_ms}.
// Time comes from the caller so every API instance agrees on it; the key
// expires once a full bucket would have refilled anyway.
var bucketScript = valkey.NewLuaScript(`
local key = KEYS[1]
local rate, burst, now = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])

local state = redis.call('HMGET', key, 'tokens', 'at')
local tokens = tonumber(state[1]) or burst
local at = tonumber(state[2]) or now
if now > at then
  tokens = math.min(burst, tokens + (now - at) / 1000 * rate)
end

local allowed, retry = 0, 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  retry = math.ceil((1 - tokens) / rate * 1000)
end

redis.call('HSET', key, 'tokens', tokens, 'at', now)
redis.call('PEXPIRE', key, math.ceil(burst / rate * 1000) + 1000)
return {allowed, retry}
`)

// Limiter enforces rate per second with bursts of burst, per key.
type Limiter struct {
	client valkey.Client
	rate   float64
	burst  int
	now    func() time.Time
}

// New returns a limiter.
func New(client valkey.Client, ratePerSec float64, burst int) *Limiter {
	return &Limiter{client: client, rate: ratePerSec, burst: burst, now: time.Now}
}

// Allow takes one token from key's bucket. When refused, retryAfter says
// how long until a token is available.
func (l *Limiter) Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error) {
	res, err := bucketScript.Exec(ctx, l.client, []string{"ratelimit:" + key}, []string{
		strconv.FormatFloat(l.rate, 'f', -1, 64),
		strconv.Itoa(l.burst),
		strconv.FormatInt(l.now().UnixMilli(), 10),
	}).AsIntSlice()
	if err != nil {
		return false, 0, fmt.Errorf("ratelimit: %w", err)
	}
	return res[0] == 1, time.Duration(res[1]) * time.Millisecond, nil
}
