package agents

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var (
	secret = []byte("test-secret")
	now    = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
)

func TestSignAndVerify(t *testing.T) {
	tok := Sign(secret, Claims{AppID: "app_1", AgentID: "agt_1", Name: "Ravi", Vehicle: "bike"}, time.Hour, now)
	c, err := Verify(secret, tok, now.Add(30*time.Minute))
	if err != nil || c.AppID != "app_1" || c.AgentID != "agt_1" || c.Name != "Ravi" || c.RiderID() != "app_1/agt_1" {
		t.Fatalf("verify: %+v %v", c, err)
	}
}

func TestRejectsBadTokens(t *testing.T) {
	tok := Sign(secret, Claims{AppID: "app_1", AgentID: "agt_1", Name: "Ravi", Vehicle: "bike"}, time.Hour, now)
	payload, sig, _ := strings.Cut(strings.TrimPrefix(tok, "at_"), ".")

	// Re-sign the same claims for another app: the signature won't match.
	forged := Sign(secret, Claims{AppID: "app_2", AgentID: "agt_1"}, time.Hour, now)
	forgedPayload, _, _ := strings.Cut(strings.TrimPrefix(forged, "at_"), ".")

	cases := map[string]string{
		"expired":                 tok,
		"wrong secret":            Sign([]byte("other"), Claims{AppID: "app_1", AgentID: "agt_1"}, time.Hour, now),
		"claims swapped, old sig": "at_" + forgedPayload + "." + sig,
		"signature cut":           "at_" + payload + "." + sig[:10],
		"no prefix":               strings.TrimPrefix(tok, "at_"),
		"empty":                   "",
		"garbage":                 "at_not.base64!",
	}
	for name, token := range cases {
		at := now
		if name == "expired" {
			at = now.Add(2 * time.Hour)
		}
		_, err := Verify(secret, token, at)
		want := ErrBadToken
		if name == "expired" {
			want = ErrTokenExpired
		}
		if !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
	}
}
