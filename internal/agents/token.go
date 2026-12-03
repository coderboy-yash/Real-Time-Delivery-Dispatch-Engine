// Package agents manages an app's riders ("agents") and the tokens their
// app uses to connect to the Rider Stream API.
//
// Agent tokens are signed, self-contained credentials:
//
//	at_<base64url(claims JSON)>.<base64url(HMAC-SHA256(secret, claims))>
//
// The gateway verifies them without a database round-trip on every
// connect; changing any byte of the claims breaks the signature. They
// expire (30 days by default). Deactivating an agent blocks its tokens
// immediately via a deny-list the gateway checks, and disconnects it.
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

// DefaultTokenTTL is how long an agent token is valid.
const DefaultTokenTTL = 30 * 24 * time.Hour

// Claims are what an agent token proves.
type Claims struct {
	AppID   string `json:"a"`
	AgentID string `json:"g"`
	Expires int64  `json:"e"` // unix seconds
}

// Errors.
var (
	ErrBadToken     = errors.New("agents: malformed or tampered token")
	ErrTokenExpired = errors.New("agents: token expired")
)

var b64 = base64.RawURLEncoding

// Sign issues a token for an agent.
func Sign(secret []byte, appID, agentID string, ttl time.Duration, now time.Time) string {
	payload, _ := json.Marshal(Claims{AppID: appID, AgentID: agentID, Expires: now.Add(ttl).Unix()})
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
