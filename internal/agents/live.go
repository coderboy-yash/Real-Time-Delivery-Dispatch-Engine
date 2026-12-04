package agents

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Valkey keys. Everything about a driver expires: the engine holds no
// lasting record of anyone's drivers.
const (
	infoPrefix   = "agentinfo:"   // + riderID: HASH name, vehicle, app — while recently online
	blockPrefix  = "agentblock:"  // + riderID: set while blocked (expires)
	blocksPrefix = "agentblocks:" // + appID: ZSET agentID -> blocked-until (for listing)
	// KickPrefix + riderID is published on block; the gateway holding that
	// driver's stream disconnects it at once.
	KickPrefix = "agentkick:"
	infoTTL    = 24 * time.Hour
)

// BlockedKey is the deny-list entry for a rider (dispatch checks it too).
func BlockedKey(riderID string) string { return blockPrefix + riderID }

// Vehicles a driver can use.
var Vehicles = []string{"bicycle", "bike", "scooter", "car"}

// ErrInvalid is returned for bad driver details.
var ErrInvalid = errors.New("agents: invalid input")

var idPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Validate checks driver details from a platform and fills defaults.
func Validate(c *Claims) error {
	c.Name, c.Vehicle = strings.TrimSpace(c.Name), strings.TrimSpace(c.Vehicle)
	if c.Vehicle == "" {
		c.Vehicle = "bike"
	}
	switch {
	case !idPattern.MatchString(c.AgentID):
		return fmt.Errorf("%w: id must be 1–64 letters, digits, '.', '_' or '-'", ErrInvalid)
	case c.Name == "" || len(c.Name) > 80:
		return fmt.Errorf("%w: name must be 1–80 characters", ErrInvalid)
	}
	for _, v := range Vehicles {
		if v == c.Vehicle {
			return nil
		}
	}
	return fmt.Errorf("%w: vehicle must be one of %v", ErrInvalid, Vehicles)
}

// Info is how a driver is shown (from their token, while online).
type Info struct {
	Name    string
	Vehicle string
}

// Live is the engine's short-lived knowledge of drivers, in Valkey.
type Live struct{ client valkey.Client }

// NewLive returns it.
func NewLive(vk valkey.Client) Live { return Live{client: vk} }

// Remember keeps a connected driver's display details for a day.
func (l Live) Remember(ctx context.Context, c Claims) error {
	key := infoPrefix + c.RiderID()
	resps := l.client.DoMulti(ctx,
		l.client.B().Hset().Key(key).FieldValue().FieldValue("name", c.Name).FieldValue("vehicle", c.Vehicle).FieldValue("app", c.AppID).Build(),
		l.client.B().Expire().Key(key).Seconds(int64(infoTTL.Seconds())).Build())
	for _, r := range resps {
		if err := r.Error(); err != nil {
			return err
		}
	}
	return nil
}

// Info returns display details of riders seen recently.
func (l Live) Info(ctx context.Context, riderIDs []string) (map[string]Info, error) {
	out := make(map[string]Info, len(riderIDs))
	if len(riderIDs) == 0 {
		return out, nil
	}
	cmds := make(valkey.Commands, len(riderIDs))
	for i, id := range riderIDs {
		cmds[i] = l.client.B().Hmget().Key(infoPrefix+id).Field("name", "vehicle").Build()
	}
	for i, r := range l.client.DoMulti(ctx, cmds...) {
		vals, err := r.ToArray()
		if err != nil {
			return nil, err
		}
		name, _ := vals[0].ToString()
		vehicle, _ := vals[1].ToString()
		if name != "" {
			out[riderIDs[i]] = Info{Name: name, Vehicle: vehicle}
		}
	}
	return out, nil
}

// IsInactive reports whether a rider is blocked (the gateway's check).
func (l Live) IsInactive(ctx context.Context, riderID string) (bool, error) {
	n, err := l.client.Do(ctx, l.client.B().Exists().Key(BlockedKey(riderID)).Build()).AsInt64()
	return n > 0, err
}

// Block stops a driver at once: refused on connect, never offered jobs,
// and disconnected now. It lasts for ttl (default: the longest a token can
// live, so any token issued before the block has expired by then).
func (l Live) Block(ctx context.Context, appID, agentID string, ttl time.Duration) (time.Time, error) {
	if ttl <= 0 || ttl > MaxTokenTTL {
		ttl = MaxTokenTTL
	}
	rider := RiderID(appID, agentID)
	until := time.Now().Add(ttl)
	for _, r := range l.client.DoMulti(ctx,
		l.client.B().Set().Key(BlockedKey(rider)).Value(strconv.FormatInt(until.Unix(), 10)).Ex(ttl).Build(),
		l.client.B().Zadd().Key(blocksPrefix+appID).ScoreMember().ScoreMember(float64(until.Unix()), agentID).Build(),
		l.client.B().Publish().Channel(KickPrefix+rider).Message("blocked").Build(),
	) {
		if err := r.Error(); err != nil {
			return time.Time{}, err
		}
	}
	return until, nil
}

// Unblock lifts a block.
func (l Live) Unblock(ctx context.Context, appID, agentID string) error {
	for _, r := range l.client.DoMulti(ctx,
		l.client.B().Del().Key(BlockedKey(RiderID(appID, agentID))).Build(),
		l.client.B().Zrem().Key(blocksPrefix+appID).Member(agentID).Build(),
	) {
		if err := r.Error(); err != nil {
			return err
		}
	}
	return nil
}

// Blocked lists an app's currently blocked drivers and until when.
func (l Live) Blocked(ctx context.Context, appID string) (map[string]time.Time, error) {
	key := blocksPrefix + appID
	now := strconv.FormatInt(time.Now().Unix(), 10)
	if err := l.client.Do(ctx, l.client.B().Zremrangebyscore().Key(key).Min("-inf").Max(now).Build()).Error(); err != nil {
		return nil, err
	}
	scores, err := l.client.Do(ctx, l.client.B().Zrange().Key(key).Min("0").Max("-1").Withscores().Build()).AsZScores()
	if err != nil {
		return nil, err
	}
	out := make(map[string]time.Time, len(scores))
	for _, z := range scores {
		out[z.Member] = time.Unix(int64(z.Score), 0)
	}
	return out, nil
}
