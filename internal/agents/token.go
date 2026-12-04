// Package agents handles a platform's delivery partners ("agents") WITHOUT
// keeping a directory of them: the platform owns its drivers' records.
//
// The platform's backend asks for a login token for one of ITS drivers,
// passing the driver's ID, name and vehicle. They travel inside the signed
// token:
//
//	at_<base64url(claims JSON)>.<base64url(HMAC-SHA256(secret, claims))>
//
// The gateway verifies it with no database call; changing any byte breaks
// the signature. The engine knows a driver only while they are online
// (live position, state and display details in Valkey, all expiring).
// Blocking a driver is an expiring deny-list entry plus an instant kick.
package agents

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DevTokenSecret signs agent tokens in local development only. Real
// deployments set AGENT_TOKEN_SECRET (shared by the jobs service, which
// issues tokens, and the gateway, which checks them).
const DevTokenSecret = "dev-agent-token-secret-local-only"

// Token lifetimes: platforms choose up to MaxTokenTTL (and refresh).
const (
	DefaultTokenTTL = 24 * time.Hour
	MaxTokenTTL     = 30 * 24 * time.Hour
)

// Claims are what an agent token proves: which platform, which of its
// drivers, and how to show that driver to a customer.
type Claims struct {
	AppID   string `json:"a"`
	AgentID string `json:"g"` // the platform's own driver ID
	Name    string `json:"n,omitempty"`
	Vehicle string `json:"v,omitempty"`
	Expires int64  `json:"e"` // unix seconds
}

// RiderID is the engine-wide ID of a platform's driver: driver IDs are the
// platform's own, so two platforms may both have a driver "17".
func (c Claims) RiderID() string { return RiderID(c.AppID, c.AgentID) }

// RiderID joins an app and its driver ID.
func RiderID(appID, agentID string) string { return appID + "/" + agentID }

// AgentIDOf returns the platform's driver ID inside a rider ID of appID
// (riderID unchanged if it is not one of appID's).
func AgentIDOf(appID, riderID string) string {
	if id, ok := strings.CutPrefix(riderID, appID+"/"); ok {
		return id
	}
	return riderID
}

// Errors.
var (
	ErrBadToken     = errors.New("agents: malformed or tampered token")
	ErrTokenExpired = errors.New("agents: token expired")
)

var b64 = base64.RawURLEncoding

// Sign issues a token. Expires in c is ignored: set from now and ttl.
func Sign(secret []byte, c Claims, ttl time.Duration, now time.Time) string {
	c.Expires = now.Add(ttl).Unix()
	payload, _ := json.Marshal(c)
	p := b64.EncodeToString(payload)
	return "at_" + p + "." + b64.EncodeToString(mac(secret, p))
}

// Verify checks a token's signature and expiry and returns its claims.
func Verify(secret []byte, token string, now time.Time) (Claims, error) {
	body, ok := strings.CutPrefix(token, "at_")
	if !ok {
		return Claims{}, ErrBadToken
	}
	p, sig, ok := strings.Cut(body, ".")
	if !ok {
		return Claims{}, ErrBadToken
	}
	got, err := b64.DecodeString(sig)
	// Constant-time comparison: timing must not reveal how much matched.
	if err != nil || !hmac.Equal(got, mac(secret, p)) {
		return Claims{}, ErrBadToken
	}
	raw, err := b64.DecodeString(p)
	if err != nil {
		return Claims{}, ErrBadToken
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil || c.AppID == "" || c.AgentID == "" {
		return Claims{}, ErrBadToken
	}
	if now.Unix() >= c.Expires {
		return Claims{}, ErrTokenExpired
	}
	return c, nil
}

func mac(secret []byte, payload string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(payload))
	return h.Sum(nil)
}
