// Package location keeps every online rider's latest position in Valkey,
// indexed by region for fast "riders near this point" searches.
//
// Valkey layout:
//
//	rider:<id>           HASH  lat, lng, ts (device ms), region, seen (server ms)
//	geo:region:<region>  GEO   riders currently in that region
//	riders:seen          ZSET  rider -> last time the server heard from them
//	geo:regions          SET   regions that have (had) riders
//
// See docs/decisions/0005.
package location

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Key names.
const (
	keyRiderPrefix  = "rider:"
	keyRegionPrefix = "geo:region:"
	keySeen         = "riders:seen"
	keyRegions      = "geo:regions"
)

// RegionKey is the GEO key holding the riders of one region.
func RegionKey(region string) string { return keyRegionPrefix + region }

// Update is one rider position to store.
type Update struct {
	RiderID    string
	Lat, Lng   float64
	Region     string
	RecordedAt time.Time // device time of the GPS fix: decides which update is newer
	ReceivedAt time.Time // server time: decides when a rider counts as offline
}

// Result of applying one update.
type Result int

// Possible results.
const (
	Stale   Result = 0 // older than (or same as) what we have: ignored
	Applied Result = 1 // position updated, same region
	Moved   Result = 2 // position updated and rider moved to a new region
)

// applyScript stores one update atomically. Running it as one script means
// no other client can ever see a rider in two regions, or a half-written
// rider.
//
// Note: the GEO keys are built inside the script rather than passed in
// KEYS. That is fine on a single Valkey node; a Valkey Cluster would need
// every key declared up front (and in one hash slot).
var applyScript = valkey.NewLuaScript(`
local rider_key, seen_key, regions_key = KEYS[1], KEYS[2], KEYS[3]
local id, lat, lng, ts, region, seen, prefix =
  ARGV[1], ARGV[2], ARGV[3], tonumber(ARGV[4]), ARGV[5], ARGV[6], ARGV[7]

local prev_ts = tonumber(redis.call('HGET', rider_key, 'ts') or '0')
if ts <= prev_ts then
  return 0
end

local result = 1
local prev_region = redis.call('HGET', rider_key, 'region')
if prev_region and prev_region ~= region then
  redis.call('ZREM', prefix .. prev_region, id)
  result = 2
end

redis.call('GEOADD', prefix .. region, lng, lat, id)
redis.call('HSET', rider_key, 'lat', lat, 'lng', lng, 'ts', ts, 'region', region, 'seen', seen)
redis.call('PEXPIRE', rider_key, 3600000)
redis.call('ZADD', seen_key, seen, id)
redis.call('SADD', regions_key, region)
return result
`)

// sweepScript removes riders not heard from since a cutoff. Atomic, so it
// is safe to run on several instances at the same time, and a rider who
// sends an update while the sweep runs is never half-removed.
var sweepScript = valkey.NewLuaScript(`
local seen_key = KEYS[1]
local cutoff, limit, region_prefix, rider_prefix = ARGV[1], ARGV[2], ARGV[3], ARGV[4]
local ids = redis.call('ZRANGEBYSCORE', seen_key, '-inf', cutoff, 'LIMIT', 0, limit)
for _, id in ipairs(ids) do
  local rider_key = rider_prefix .. id
  local region = redis.call('HGET', rider_key, 'region')
  if region then
    redis.call('ZREM', region_prefix .. region, id)
  end
  redis.call('DEL', rider_key)
  redis.call('ZREM', seen_key, id)
end
return #ids
`)

// Store reads and writes rider positions.
type Store struct {
	client valkey.Client
}

// NewStore wraps a Valkey client.
func NewStore(client valkey.Client) *Store { return &Store{client: client} }

// Apply stores a batch of updates in one round-trip (pipelined) and returns
// one Result per update, in order.
func (s *Store) Apply(ctx context.Context, updates []Update) ([]Result, error) {
	if len(updates) == 0 {
		return nil, nil
	}
	execs := make([]valkey.LuaExec, len(updates))
	for i, u := range updates {
		execs[i] = valkey.LuaExec{
			Keys: []string{keyRiderPrefix + u.RiderID, keySeen, keyRegions},
			Args: []string{
				u.RiderID,
				strconv.FormatFloat(u.Lat, 'f', 7, 64),
				strconv.FormatFloat(u.Lng, 'f', 7, 64),
				strconv.FormatInt(u.RecordedAt.UnixMilli(), 10),
				u.Region,
				strconv.FormatInt(u.ReceivedAt.UnixMilli(), 10),
				keyRegionPrefix,
			},
		}
	}

	resps := applyScript.ExecMulti(ctx, s.client, execs...)
	results := make([]Result, len(resps))
	for i, r := range resps {
		n, err := r.AsInt64()
		if err != nil {
			return nil, fmt.Errorf("location: apply %s: %w", updates[i].RiderID, err)
		}
		results[i] = Result(n)
	}
	return results, nil
}

// SweepOffline removes riders not heard from since cutoff, up to limit per
// call, and returns how many were removed.
func (s *Store) SweepOffline(ctx context.Context, cutoff time.Time, limit int) (int, error) {
	resp := sweepScript.Exec(ctx, s.client,
		[]string{keySeen},
		[]string{strconv.FormatInt(cutoff.UnixMilli(), 10), strconv.Itoa(limit), keyRegionPrefix, keyRiderPrefix},
	)
	n, err := resp.AsInt64()
	if err != nil {
		return 0, fmt.Errorf("location: sweep: %w", err)
	}
	return int(n), nil
}

// OnlineCount returns how many riders are currently online.
func (s *Store) OnlineCount(ctx context.Context) (int64, error) {
	n, err := s.client.Do(ctx, s.client.B().Zcard().Key(keySeen).Build()).AsInt64()
	if err != nil {
		return 0, fmt.Errorf("location: online count: %w", err)
	}
	return n, nil
}

// Rider is a stored rider position.
type Rider struct {
	ID       string
	Lat, Lng float64
}

// RidersInRegion returns every rider currently in a region, with position.
func (s *Store) RidersInRegion(ctx context.Context, region string) ([]Rider, error) {
	// A box far larger than any region returns all of its members.
	cmd := s.client.B().Geosearch().Key(RegionKey(region)).
		Fromlonlat(77.6, 13.0).Bybox(500).Height(500).Km().
		Withcoord().Build()
	locs, err := s.client.Do(ctx, cmd).AsGeosearch()
	if err != nil {
		return nil, fmt.Errorf("location: riders in %s: %w", region, err)
	}
	out := make([]Rider, len(locs))
	for i, l := range locs {
		out[i] = Rider{ID: l.Name, Lat: l.Latitude, Lng: l.Longitude}
	}
	return out, nil
}

// AllRiders returns every online rider with position, reading all regions
// in one pipelined round-trip. Used by the demo UI's live map.
func (s *Store) AllRiders(ctx context.Context) ([]Rider, error) {
	regions, err := s.Regions(ctx)
	if err != nil {
		return nil, err
	}
	cmds := make(valkey.Commands, len(regions))
	for i, region := range regions {
		cmds[i] = s.client.B().Geosearch().Key(RegionKey(region)).
			Fromlonlat(77.6, 13.0).Bybox(500).Height(500).Km().
			Withcoord().Build()
	}
	var out []Rider
	for i, resp := range s.client.DoMulti(ctx, cmds...) {
		locs, err := resp.AsGeosearch()
		if err != nil {
			return nil, fmt.Errorf("location: riders in %s: %w", regions[i], err)
		}
		for _, l := range locs {
			out = append(out, Rider{ID: l.Name, Lat: l.Latitude, Lng: l.Longitude})
		}
	}
	return out, nil
}

// ActiveRegions returns how many regions have at least one rider right now.
func (s *Store) ActiveRegions(ctx context.Context) (int, error) {
	regions, err := s.Regions(ctx)
	if err != nil {
		return 0, err
	}
	cmds := make(valkey.Commands, len(regions))
	for i, region := range regions {
		cmds[i] = s.client.B().Zcard().Key(RegionKey(region)).Build()
	}
	active := 0
	for _, resp := range s.client.DoMulti(ctx, cmds...) {
		n, err := resp.AsInt64()
		if err != nil {
			return 0, fmt.Errorf("location: active regions: %w", err)
		}
		if n > 0 {
			active++
		}
	}
	return active, nil
}

// Regions returns every region that has (had) riders.
func (s *Store) Regions(ctx context.Context) ([]string, error) {
	regions, err := s.client.Do(ctx, s.client.B().Smembers().Key(keyRegions).Build()).AsStrSlice()
	if err != nil {
		return nil, fmt.Errorf("location: regions: %w", err)
	}
	return regions, nil
}
