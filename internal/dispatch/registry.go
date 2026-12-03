package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Registry lets the console see the dispatch cluster: which instances are
// alive, which partitions (zones) each owns with which epoch, and a feed
// of notable events (takeovers, fenced writes). Purely informational —
// correctness never depends on it.
type Registry struct {
	client  valkey.Client
	id      string
	pid     int
	started time.Time
}

const (
	keyInstances = "dispatch:instances" // HASH id -> Instance JSON
	keyEvents    = "dispatch:events"    // STREAM of ClusterEvent
)

// NewRegistry registers this process under id.
func NewRegistry(client valkey.Client, id string) *Registry {
	return &Registry{client: client, id: id, pid: os.Getpid(), started: time.Now()}
}

// Instance is one dispatch instance as the console shows it.
type Instance struct {
	ID         string          `json:"id"`
	PID        int             `json:"pid"`
	StartedAt  int64           `json:"startedAt"` // unix ms
	LastSeen   int64           `json:"lastSeen"`  // unix ms of last heartbeat
	Partitions map[int32]int64 `json:"partitions"`
	OpenJobs   int             `json:"openJobs"`
}

// Heartbeat publishes this instance's ownership. A paused or dead instance
// simply stops updating LastSeen.
func (r *Registry) Heartbeat(ctx context.Context, owned map[int32]int64, openJobs int) {
	b, _ := json.Marshal(Instance{
		ID: r.id, PID: r.pid, StartedAt: r.started.UnixMilli(), LastSeen: time.Now().UnixMilli(),
		Partitions: owned, OpenJobs: openJobs,
	})
	_ = r.client.Do(ctx, r.client.B().Hset().Key(keyInstances).FieldValue().FieldValue(r.id, string(b)).Build()).Error()
}

// Event appends to the cluster event feed (capped at ~500 entries).
func (r *Registry) Event(ctx context.Context, kind, msg string) {
	_ = r.client.Do(ctx, r.client.B().Xadd().Key(keyEvents).Maxlen().Almost().Threshold("500").Id("*").
		FieldValue().FieldValue("instance", r.id).FieldValue("kind", kind).FieldValue("msg", msg).Build()).Error()
}

// ClusterEvent is one line of the cluster event feed.
type ClusterEvent struct {
	At       int64  `json:"at"` // unix ms
	Instance string `json:"instance"`
	Kind     string `json:"kind"`
	Msg      string `json:"msg"`
}

// ReadInstances returns every registered instance, sorted by ID.
func ReadInstances(ctx context.Context, client valkey.Client) ([]Instance, error) {
	m, err := client.Do(ctx, client.B().Hgetall().Key(keyInstances).Build()).AsStrMap()
	if err != nil {
		return nil, err
	}
	out := make([]Instance, 0, len(m))
	for _, raw := range m {
		var in Instance
		if json.Unmarshal([]byte(raw), &in) == nil {
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ReadEvents returns the newest n cluster events, newest first.
func ReadEvents(ctx context.Context, client valkey.Client, n int) ([]ClusterEvent, error) {
	entries, err := client.Do(ctx, client.B().Xrevrange().Key(keyEvents).End("+").Start("-").Count(int64(n)).Build()).AsXRange()
	if err != nil {
		return nil, err
	}
	out := make([]ClusterEvent, 0, len(entries))
	for _, e := range entries {
		at, _ := strconv.ParseInt(e.ID[:indexByte(e.ID, '-')], 10, 64)
		out = append(out, ClusterEvent{At: at, Instance: e.FieldValues["instance"], Kind: e.FieldValues["kind"], Msg: e.FieldValues["msg"]})
	}
	return out, nil
}

// ForgetInstance removes an instance from the registry (console cleanup of
// instances that are gone for good).
func ForgetInstance(ctx context.Context, client valkey.Client, id string) error {
	if id == "" {
		return fmt.Errorf("empty instance id")
	}
	return client.Do(ctx, client.B().Hdel().Key(keyInstances).Field(id).Build()).Error()
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return len(s)
}
