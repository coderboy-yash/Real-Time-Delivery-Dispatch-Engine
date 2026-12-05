// Package location keeps every online rider's latest position in Valkey,
// indexed by region for fast "riders near this point" searches.
//
// Valkey layout — each app's riders are indexed separately, so one app's
// searches can never see another app's riders:
//
//	rider:<id>            HASH  lat, lng, ts (device ms), region, app, gk (its geo key), seen (server ms)
//	geo:<app>:<region>    GEO   that app's riders currently in that region
//	riders:seen           ZSET  rider -> last time the server heard from them
//	geo:keys              SET   every geo:<app>:<region> key that has (had) riders
//
// See docs/decisions/0005.
package location

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Key names.
const (
	keyRiderPrefix = "rider:"
	keyGeoPrefix   = "geo:"
	keySeen        = "riders:seen"
	keyGeoKeys     = "geo:keys"
)

// KeySeen is the ZSET of rider -> last time the server heard from them (ms).
const KeySeen = keySeen

// RegionKey is the GEO key holding one app's riders in one region.
func RegionKey(appID, region string) string { return keyGeoPrefix + appID + ":" + region }

// Update is one rider position to store.
type Update struct {
	AppID      string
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
local rider_key, seen_key, keys_key = KEYS[1], KEYS[2], KEYS[3]
local id, lat, lng, ts, region, seen, gk, app =
  ARGV[1], ARGV[2], ARGV[3], tonumber(ARGV[4]), ARGV[5], ARGV[6], ARGV[7], ARGV[8]

local prev_ts = tonumber(redis.call('HGET', rider_key, 'ts') or '0')
if ts <= prev_ts then
  return 0
end

local result = 1
local prev_gk = redis.call('HGET', rider_key, 'gk')
if prev_gk and prev_gk ~= gk then
  redis.call('ZREM', prev_gk, id)
  result = 2
end

redis.call('GEOADD', gk, lng, lat, id)
redis.call('HSET', rider_key, 'lat', lat, 'lng', lng, 'ts', ts, 'region', region, 'app', app, 'gk', gk, 'seen', seen)
redis.call('PEXPIRE', rider_key, 3600000)
redis.call('ZADD', seen_key, seen, id)
redis.call('SADD', keys_key, gk)
return result
`)

// sweepScript removes riders not heard from since a cutoff. Atomic, so it
// is safe to run on several instances at the same time, and a rider who
// sends an update while the sweep runs is never half-removed.
var sweepScript = valkey.NewLuaScript(`
local seen_key = KEYS[1]
local cutoff, limit, rider_prefix = ARGV[1], ARGV[2], ARGV[3]
local ids = redis.call('ZRANGEBYSCORE', seen_key, '-inf', cutoff, 'LIMIT', 0, limit)
for _, id in ipairs(ids) do
  local rider_key = rider_prefix .. id
  local gk = redis.call('HGET', rider_key, 'gk')
  if gk then
    redis.call('ZREM', gk, id)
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
			Keys: []string{keyRiderPrefix + u.RiderID, keySeen, keyGeoKeys},
			Args: []string{
				u.RiderID,
				strconv.FormatFloat(u.Lat, 'f', 7, 64),
				strconv.FormatFloat(u.Lng, 'f', 7, 64),
				strconv.FormatInt(u.RecordedAt.UnixMilli(), 10),
				u.Region,
				strconv.FormatInt(u.ReceivedAt.UnixMilli(), 10),
				RegionKey(u.AppID, u.Region),
				u.AppID,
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
		[]string{strconv.FormatInt(cutoff.UnixMilli(), 10), strconv.Itoa(limit), keyRiderPrefix},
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
	AppID    string
	Lat, Lng float64
}

// RidersInRegion returns every rider of an app currently in a region.
func (s *Store) RidersInRegion(ctx context.Context, appID, region string) ([]Rider, error) {
	// A box far larger than any region returns all of its members.
	cmd := s.client.B().Geosearch().Key(RegionKey(appID, region)).
		Fromlonlat(77.6, 13.0).Bybox(500).Height(500).Km().
		Withcoord().Build()
	locs, err := s.client.Do(ctx, cmd).AsGeosearch()
	if err != nil {
		return nil, fmt.Errorf("location: riders in %s: %w", region, err)
	}
	out := make([]Rider, len(locs))
	for i, l := range locs {
		out[i] = Rider{ID: l.Name, AppID: appID, Lat: l.Latitude, Lng: l.Longitude}
	}
	return out, nil
}

// AllRiders returns every online rider of every app, with position, reading
// all geo keys in one pipelined round-trip. Used by the operator's console.
func (s *Store) AllRiders(ctx context.Context) ([]Rider, error) {
	keys, err := s.geoKeys(ctx)
	if err != nil {
		return nil, err
	}
	cmds := make(valkey.Commands, len(keys))
	for i, k := range keys {
		cmds[i] = s.client.B().Geosearch().Key(k).
			Fromlonlat(77.6, 13.0).Bybox(500).Height(500).Km().
			Withcoord().Build()
	}
	var out []Rider
	for i, resp := range s.client.DoMulti(ctx, cmds...) {
		locs, err := resp.AsGeosearch()
		if err != nil {
			return nil, fmt.Errorf("location: riders in %s: %w", keys[i], err)
		}
		app := appOfKey(keys[i])
		for _, l := range locs {
			out = append(out, Rider{ID: l.Name, AppID: app, Lat: l.Latitude, Lng: l.Longitude})
		}
	}
	return out, nil
}

// ActiveRegions returns how many regions have at least one rider (of any
// app) right now.
func (s *Store) ActiveRegions(ctx context.Context) (int, error) {
	keys, err := s.geoKeys(ctx)
	if err != nil {
		return 0, err
	}
	cmds := make(valkey.Commands, len(keys))
	for i, k := range keys {
		cmds[i] = s.client.B().Zcard().Key(k).Build()
	}
	active := map[string]bool{}
	for i, resp := range s.client.DoMulti(ctx, cmds...) {
		n, err := resp.AsInt64()
		if err != nil {
			return 0, fmt.Errorf("location: active regions: %w", err)
		}
		if n > 0 {
			active[regionOfKey(keys[i])] = true
		}
	}
	return len(active), nil
}

func (s *Store) geoKeys(ctx context.Context) ([]string, error) {
	keys, err := s.client.Do(ctx, s.client.B().Smembers().Key(keyGeoKeys).Build()).AsStrSlice()
	if err != nil {
		return nil, fmt.Errorf("location: geo keys: %w", err)
	}
	return keys, nil
}

// appOfKey / regionOfKey split "geo:<app>:<region>".
func appOfKey(k string) string {
	rest := strings.TrimPrefix(k, keyGeoPrefix)
	app, _, _ := strings.Cut(rest, ":")
	return app
}

func regionOfKey(k string) string {
	rest := strings.TrimPrefix(k, keyGeoPrefix)
	_, region, _ := strings.Cut(rest, ":")
	return region
}

// Positions returns the current position of each listed rider that is
// online and belongs to appID (one pipelined round-trip). Offline riders
// are absent from the result.
func (s *Store) Positions(ctx context.Context, appID string, ids []string) (map[string]Rider, error) {
	out := make(map[string]Rider, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	cmds := make(valkey.Commands, len(ids))
	for i, id := range ids {
		cmds[i] = s.client.B().Hmget().Key(keyRiderPrefix+id).Field("lat", "lng", "app").Build()
	}
	for i, resp := range s.client.DoMulti(ctx, cmds...) {
		vals, err := resp.ToArray()
		if err != nil {
			return nil, fmt.Errorf("location: positions: %w", err)
		}
		lat, err1 := vals[0].AsFloat64()
		lng, err2 := vals[1].AsFloat64()
		app, _ := vals[2].ToString()
		if err1 != nil || err2 != nil || app != appID {
			continue // offline, or not this app's rider
		}
		out[ids[i]] = Rider{ID: ids[i], AppID: app, Lat: lat, Lng: lng}
	}
	return out, nil
}

// RidersOfApp returns every online rider of one app, with position.
func (s *Store) RidersOfApp(ctx context.Context, appID string) ([]Rider, error) {
	keys, err := s.geoKeys(ctx)
	if err != nil {
		return nil, err
	}
	var out []Rider
	for _, k := range keys {
		if appOfKey(k) != appID {
			continue
		}
		rs, err := s.RidersInRegion(ctx, appID, regionOfKey(k))
		if err != nil {
			return nil, err
		}
		out = append(out, rs...)
	}
	return out, nil
}
