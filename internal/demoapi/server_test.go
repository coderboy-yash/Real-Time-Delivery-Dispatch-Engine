package demoapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// dial starts a test server and opens a WebSocket to it.
func dial(t *testing.T, shutdown context.Context) *websocket.Conn {
	t.Helper()
	srv := New(shutdown, discard, Options{Version: "test", Heartbeat: 20 * time.Millisecond})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

// read returns the next message's type and raw data.
func read(t *testing.T, conn *websocket.Conn) (string, json.RawMessage) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var msg struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatalf("bad message %s: %v", raw, err)
	}
	return msg.Type, msg.Data
}

func TestStreamSendsHelloThenHeartbeats(t *testing.T) {
	conn := dial(t, context.Background())

	typ, data := read(t, conn)
	if typ != "hello" {
		t.Fatalf("first message type = %q, want hello", typ)
	}
	var hello Hello
	if err := json.Unmarshal(data, &hello); err != nil || hello.Service != "demo-api" || hello.Version != "test" {
		t.Fatalf("unexpected hello: %s (%v)", data, err)
	}

	for i := 0; i < 2; i++ {
		if typ, _ := read(t, conn); typ != "heartbeat" {
			t.Fatalf("message %d type = %q, want heartbeat", i+2, typ)
		}
	}
}

func TestShutdownClosesOpenConnections(t *testing.T) {
	shutdown, stop := context.WithCancel(context.Background())
	conn := dial(t, shutdown)
	read(t, conn) // hello

	stop()

	// Keep reading until the server's close frame arrives.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for {
		_, _, err := conn.Read(ctx)
		if err == nil {
			continue // a heartbeat sent just before shutdown
		}
		if got := websocket.CloseStatus(err); got != websocket.StatusGoingAway {
			t.Fatalf("close status = %v (err %v), want StatusGoingAway", got, err)
		}
		return
	}
}

func TestCheckSafeToRun(t *testing.T) {
	cases := []struct {
		demoMode bool
		addr     string
		ok       bool
	}{
		{true, "127.0.0.1:8090", true},
		{true, "localhost:8090", true},
		{true, "[::1]:8090", true},
		{false, "127.0.0.1:8090", false}, // demo mode off
		{true, "0.0.0.0:8090", false},    // all interfaces
		{true, ":8090", false},           // all interfaces
		{true, "192.168.1.5:8090", false},
		{true, "not-an-address", false},
	}
	for _, c := range cases {
		err := CheckSafeToRun(c.demoMode, c.addr)
		if (err == nil) != c.ok {
			t.Errorf("CheckSafeToRun(%v, %q) = %v, want ok=%v", c.demoMode, c.addr, err, c.ok)
		}
	}
}
