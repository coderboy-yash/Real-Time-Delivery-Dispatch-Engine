// Package tracking issues the tokens that let a platform's customer watch
// ONE delivery live — in Dispatch Engine's hosted tracking page, embedded
// in the platform's site or app — without any API key in the browser.
//
//	tt_<base64url(claims JSON)>.<base64url(HMAC-SHA256("tracking|" + claims))>
//
// The token names the app and the job and expires; the signature is
// domain-separated from agent tokens, so one can never stand in for the
// other even with the same secret.
package tracking

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DevSecret signs tracking tokens in local development only.
const DevSecret = "dev-tracking-token-secret-local-only"

// DefaultTTL is how long a customer can follow an order.
const DefaultTTL = 24 * time.Hour

// Claims are what a tracking token proves.
type Claims struct {
	AppID   string `json:"a"`
	JobID   string `json:"j"`
	Expires int64  `json:"e"`
}

// Errors.
var (
	ErrBadToken = errors.New("tracking: malformed or tampered token")
	ErrExpired  = errors.New("tracking: token expired")
)

var b64 = base64.RawURLEncoding

// Sign issues a token for one job.
func Sign(secret []byte, appID, jobID string, ttl time.Duration, now time.Time) string {
	payload, _ := json.Marshal(Claims{AppID: appID, JobID: jobID, Expires: now.Add(ttl).Unix()})
	p := b64.EncodeToString(payload)
	return "tt_" + p + "." + b64.EncodeToString(mac(secret, p))
}

// Verify checks a token and returns its claims.
func Verify(secret []byte, token string, now time.Time) (Claims, error) {
	body, ok := strings.CutPrefix(token, "tt_")
	if !ok {
		return Claims{}, ErrBadToken
	}
	p, sig, ok := strings.Cut(body, ".")
	if !ok {
		return Claims{}, ErrBadToken
	}
	got, err := b64.DecodeString(sig)
	if err != nil || !hmac.Equal(got, mac(secret, p)) {
		return Claims{}, ErrBadToken
	}
	raw, err := b64.DecodeString(p)
	if err != nil {
		return Claims{}, ErrBadToken
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil || c.AppID == "" || c.JobID == "" {
		return Claims{}, ErrBadToken
	}
	if now.Unix() >= c.Expires {
		return Claims{}, ErrExpired
	}
	return c, nil
}

func mac(secret []byte, payload string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte("tracking|" + payload))
	return h.Sum(nil)
}
