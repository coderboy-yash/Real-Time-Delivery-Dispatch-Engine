package tracking

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"time"
)

// Ops links let a platform's own staff watch ALL of the platform's riders
// and live orders on Dispatch Engine's hosted ops map, embedded in the
// platform's admin, without an API key in the browser. Read-only.
//
//	ot_<base64url(claims JSON)>.<base64url(HMAC-SHA256("ops|" + claims))>
//
// Domain-separated from tracking and agent tokens: none can stand in for
// another, even with the same secret.

// OpsTTL is how long an ops link works: about a shift.
const OpsTTL = 12 * time.Hour

// OpsClaims are what an ops token proves.
type OpsClaims struct {
	AppID   string `json:"a"`
	Expires int64  `json:"e"`
}

// SignOps issues an ops token for an app.
func SignOps(secret []byte, appID string, ttl time.Duration, now time.Time) string {
	payload, _ := json.Marshal(OpsClaims{AppID: appID, Expires: now.Add(ttl).Unix()})
	p := b64.EncodeToString(payload)
	return "ot_" + p + "." + b64.EncodeToString(opsMAC(secret, p))
}

// VerifyOps checks an ops token and returns its claims.
func VerifyOps(secret []byte, token string, now time.Time) (OpsClaims, error) {
	body, ok := strings.CutPrefix(token, "ot_")
	if !ok {
		return OpsClaims{}, ErrBadToken
	}
	p, sig, ok := strings.Cut(body, ".")
	if !ok {
		return OpsClaims{}, ErrBadToken
	}
	got, err := b64.DecodeString(sig)
	if err != nil || !hmac.Equal(got, opsMAC(secret, p)) {
		return OpsClaims{}, ErrBadToken
	}
	raw, err := b64.DecodeString(p)
	if err != nil {
		return OpsClaims{}, ErrBadToken
	}
	var c OpsClaims
	if err := json.Unmarshal(raw, &c); err != nil || c.AppID == "" {
		return OpsClaims{}, ErrBadToken
	}
	if now.Unix() >= c.Expires {
		return OpsClaims{}, ErrExpired
	}
	return c, nil
}

func opsMAC(secret []byte, payload string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte("ops|" + payload))
	return h.Sum(nil)
}
