package tracking

import (
	"errors"
	"testing"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/agents"
)

var (
	secret = []byte("s")
	now    = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
)

func TestTrackingToken(t *testing.T) {
	tok := Sign(secret, "app_1", "job_1", time.Hour, now)
	if c, err := Verify(secret, tok, now); err != nil || c.JobID != "job_1" || c.AppID != "app_1" {
		t.Fatalf("verify: %+v %v", c, err)
	}
	if _, err := Verify(secret, tok, now.Add(2*time.Hour)); !errors.Is(err, ErrExpired) {
		t.Errorf("expired: %v", err)
	}
	if _, err := Verify([]byte("other"), tok, now); !errors.Is(err, ErrBadToken) {
		t.Errorf("wrong secret: %v", err)
	}
	// An agent token signed with the same secret must not pass as a tracking
	// token, even with its prefix swapped: the signatures are domain-separated.
	agentTok := agents.Sign(secret, agents.Claims{AppID: "app_1", AgentID: "job_1"}, time.Hour, now)
	if _, err := Verify(secret, "tt_"+agentTok[len("at_"):], now); !errors.Is(err, ErrBadToken) {
		t.Errorf("agent token accepted as tracking token: %v", err)
	}
}
