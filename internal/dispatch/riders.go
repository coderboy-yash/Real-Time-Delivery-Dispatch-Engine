// Package dispatch matches jobs to riders: find nearby available riders,
// rank them by real road ETA, offer the job to the best one, handle
// accept / decline / timeout, and follow the trip to delivery.
//
// See docs/decisions/0006-job-assignment.md.
package dispatch

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/location"
)

// Rider states kept in Valkey. A rider with no entry is available.
const (
	StateOffered = "offered"
	StateOnJob   = "on_job"
)

const (
	keyRiderStates = "riders:state" // HASH rider -> offered | on_job
	keyLeasePrefix = "lease:rider:" // STRING rider -> job ID, with expiry
	inboxPrefix    = "inbox:"       // pub/sub channel per rider
)

// InboxChannel is the pub/sub channel the gateway listens on for a rider.
func InboxChannel(riderID string) string { return inboxPrefix + riderID }

// InboxPattern matches every rider's inbox channel.
const InboxPattern = inboxPrefix + "*"

// RiderIDFromChannel extracts the rider ID from an inbox channel name.
func RiderIDFromChannel(ch string) string { return ch[len(inboxPrefix):] }

// Candidate is a rider who could take a job.
type Candidate struct {
	ID        string
	Pos       geo.LatLng
	StraightM float64 // straight-line distance to the pickup
	ETAS      float64 // road travel time to the pickup (filled by ranking)
}

// Riders is dispatch's view of riders in Valkey: where they are (written by
// the location service), whether they are free, leases, and their inbox.
type Riders struct {
	client valkey.Client
}

// NewRiders wraps a Valkey client.
func NewRiders(client valkey.Client) *Riders { return &Riders{client: client} }

// Nearby returns available riders OF ONE APP within radiusM of p, nearest
// first, at most limit. It searches p's zone and the six around it in that
// app's own index only — another app's riders are never even read — and
// skips riders who are offered / on a job, deactivated, or in exclude.
func (r *Riders) Nearby(ctx context.Context, appID string, p geo.LatLng, radiusM float64, limit int, exclude map[string]bool) ([]Candidate, error) {
	region, err := geo.RegionOf(p)
	if err != nil {
		return nil, err
	}
	zones, err := geo.Neighbors(region)
	if err != nil {
		return nil, err
	}

	cmds := make(valkey.Commands, len(zones))
	for i, z := range zones {
		cmds[i] = r.client.B().Geosearch().Key(location.RegionKey(appID, string(z))).
			Fromlonlat(p.Lng, p.Lat).Byradius(radiusM).M().Asc().Count(int64(limit * 2)).
			Withcoord().Withdist().Build()
	}
	var found []Candidate
	for _, resp := range r.client.DoMulti(ctx, cmds...) {
		locs, err := resp.AsGeosearch()
		if err != nil {
			return nil, fmt.Errorf("dispatch: nearby: %w", err)
		}
		for _, l := range locs {
			if exclude[l.Name] {
				continue
			}
			found = append(found, Candidate{ID: l.Name, Pos: geo.LatLng{Lat: l.Latitude, Lng: l.Longitude}, StraightM: l.Dist})
		}
	}
	if len(found) == 0 {
		return nil, nil
	}

	// Drop riders who are busy or blocked.
	ids := make([]string, len(found))
	for i, c := range found {
		ids[i] = c.ID
	}
	cmds = make(valkey.Commands, 0, len(ids)+1)
	cmds = append(cmds, r.client.B().Hmget().Key(keyRiderStates).Field(ids...).Build())
	for _, id := range ids {
		cmds = append(cmds, r.client.B().Exists().Key(agents.BlockedKey(id)).Build())
	}
	resps := r.client.DoMulti(ctx, cmds...)
	states, err := resps[0].ToArray()
	if err != nil {
		return nil, fmt.Errorf("dispatch: rider states: %w", err)
	}
	inactive := make([]int64, len(ids))
	for i := range ids {
		if inactive[i], err = resps[i+1].AsInt64(); err != nil {
			return nil, fmt.Errorf("dispatch: blocked agents: %w", err)
		}
	}
	free := found[:0]
	for i, c := range found {
		if s, err := states[i].ToString(); err == nil && s != "" {
			continue // offered or on a job
		}
		if inactive[i] == 1 {
			continue // blocked by its platform
		}
		free = append(free, c)
	}
	sort.Slice(free, func(i, j int) bool { return free[i].StraightM < free[j].StraightM })
	if len(free) > limit {
		free = free[:limit]
	}
	return free, nil
}

// TryLease reserves a rider for a job until ttl passes. Only one job can
// hold a rider's lease; false means someone else holds it.
func (r *Riders) TryLease(ctx context.Context, riderID, jobID string, ttl time.Duration) (bool, error) {
	err := r.client.Do(ctx, r.client.B().Set().Key(keyLeasePrefix+riderID).Value(jobID).Nx().
		Px(ttl).Build()).Error()
	if valkey.IsValkeyNil(err) {
		return false, nil
	}
	return err == nil, err
}

// releaseScript deletes a lease only if it is still held by the same job,
// so a slow caller can never delete a lease someone else took after ours
// expired.
var releaseScript = valkey.NewLuaScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0`)

// ReleaseLease frees a rider's lease if jobID still holds it.
func (r *Riders) ReleaseLease(ctx context.Context, riderID, jobID string) error {
	return releaseScript.Exec(ctx, r.client, []string{keyLeasePrefix + riderID}, []string{jobID}).Error()
}

// SetState marks a rider offered or on a job.
func (r *Riders) SetState(ctx context.Context, riderID, state string) error {
	return r.client.Do(ctx, r.client.B().Hset().Key(keyRiderStates).FieldValue().FieldValue(riderID, state).Build()).Error()
}

// SetAvailable marks a rider free.
func (r *Riders) SetAvailable(ctx context.Context, riderID string) error {
	return r.client.Do(ctx, r.client.B().Hdel().Key(keyRiderStates).Field(riderID).Build()).Error()
}

// States returns every non-available rider's state (for the console).
func (r *Riders) States(ctx context.Context) (map[string]string, error) {
	return r.client.Do(ctx, r.client.B().Hgetall().Key(keyRiderStates).Build()).AsStrMap()
}

// StatesOf returns the state of each listed rider: offered, on_job, or ""
// when available.
func (r *Riders) StatesOf(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	vals, err := r.client.Do(ctx, r.client.B().Hmget().Key(keyRiderStates).Field(ids...).Build()).ToArray()
	if err != nil {
		return nil, fmt.Errorf("dispatch: rider states: %w", err)
	}
	for i, v := range vals {
		if s, err := v.ToString(); err == nil {
			out[ids[i]] = s
		}
	}
	return out, nil
}

// Send publishes a message to a rider's inbox. Fire-and-forget: if no
// gateway delivers it, the offer simply expires (see decision 0006).
func (r *Riders) Send(ctx context.Context, riderID string, payload []byte) error {
	return r.client.Do(ctx, r.client.B().Publish().Channel(InboxChannel(riderID)).Message(valkey.BinaryString(payload)).Build()).Error()
}

// LastSeen returns when the server last heard from each rider. Riders
// missing from the result are offline (silent for 30 s and swept).
func (r *Riders) LastSeen(ctx context.Context, ids []string) (map[string]time.Time, error) {
	out := make(map[string]time.Time, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	scores, err := r.client.Do(ctx, r.client.B().Zmscore().Key(location.KeySeen).Member(ids...).Build()).ToArray()
	if err != nil {
		return nil, fmt.Errorf("dispatch: last seen: %w", err)
	}
	for i, v := range scores {
		if ms, err := v.AsFloat64(); err == nil {
			out[ids[i]] = time.UnixMilli(int64(ms))
		}
	}
	return out, nil
}
