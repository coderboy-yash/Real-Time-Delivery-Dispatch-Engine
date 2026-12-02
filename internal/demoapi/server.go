// Package demoapi is the backend of the demo UI.
//
// It streams the system's live state to the browser over a WebSocket and,
// in later phases, runs demo controls (simulator settings, failure
// scenarios that kill or pause containers). Because it will be able to break
// things on purpose, it only ever runs locally and only in demo mode — see
// CheckSafeToRun.
//
// Phase 0: the stream sends a hello message and a heartbeat every second,
// so the UI can show that it is connected.
package demoapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Message is the envelope of everything sent to the UI. Type tells the UI
// how to read Data. Keep in sync with web/src/live/messages.ts.
type Message struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// Hello is the first message on every connection.
type Hello struct {
	Service   string    `json:"service"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
}

// Heartbeat proves the connection is alive.
type Heartbeat struct {
	ServerTime time.Time `json:"serverTime"`
}

// Server serves the demo API.
type Server struct {
	log       *slog.Logger
	version   string
	startedAt time.Time
	heartbeat time.Duration
	// shutdown is cancelled when the HTTP server shuts down. WebSocket
	// connections are long-lived and http.Server.Shutdown does not wait for
	// or close them, so each one watches this context and closes itself.
	shutdown context.Context
}

// Options configures a Server.
type Options struct {
	Version   string
	Heartbeat time.Duration // default 1s
}

// New returns a Server. shutdown must be cancelled when the service stops.
func New(shutdown context.Context, log *slog.Logger, opts Options) *Server {
	if opts.Heartbeat <= 0 {
		opts.Heartbeat = time.Second
	}
	return &Server{
		log:       log,
		version:   opts.Version,
		startedAt: time.Now().UTC(),
		heartbeat: opts.Heartbeat,
		shutdown:  shutdown,
	}
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /ws", s.handleWS)
	return mux
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// The Vite dev server (port 5173) proxies the browser's connection.
		OriginPatterns: []string{"localhost:5173", "127.0.0.1:5173"},
	})
	if err != nil {
		s.log.Warn("websocket accept failed", "error", err)
		return
	}
	defer func() { _ = conn.CloseNow() }()

	// We never expect messages from the browser yet. CloseRead keeps
	// reading control frames (ping/close) in the background and returns a
	// context that is cancelled when the client disconnects.
	//
	// It must NOT be given the shutdown context: in this library, cancelling
	// a read's context closes the connection immediately, and then we could
	// not send a proper "going away" close frame on shutdown.
	clientGone := conn.CloseRead(r.Context())

	// The stream stops when the client leaves OR the server shuts down.
	ctx, cancel := context.WithCancel(clientGone)
	defer cancel()
	stopOnShutdown := context.AfterFunc(s.shutdown, cancel)
	defer stopOnShutdown()

	s.log.Info("ui connected", "remote", r.RemoteAddr)
	err = s.stream(ctx, conn)
	switch {
	case s.shutdown.Err() != nil:
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
	case err != nil && !isClientGone(err):
		s.log.Warn("ui stream ended with error", "error", err)
	}
	s.log.Info("ui disconnected", "remote", r.RemoteAddr)
}

func (s *Server) stream(ctx context.Context, conn *websocket.Conn) error {
	hello := Hello{Service: "demo-api", Version: s.version, StartedAt: s.startedAt}
	if err := s.send(ctx, conn, "hello", hello); err != nil {
		return err
	}

	ticker := time.NewTicker(s.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case now := <-ticker.C:
			if err := s.send(ctx, conn, "heartbeat", Heartbeat{ServerTime: now.UTC()}); err != nil {
				return err
			}
		}
	}
}

// send writes one message, giving up after 5s so one stuck browser can
// never block the server.
func (s *Server) send(ctx context.Context, conn *websocket.Conn, typ string, data any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, Message{Type: typ, Data: data})
}

func isClientGone(err error) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	status := websocket.CloseStatus(err)
	return status == websocket.StatusNormalClosure || status == websocket.StatusGoingAway
}

// CheckSafeToRun refuses to run unless demo mode is explicitly on and the
// listen address is loopback-only. The demo API will be able to kill and
// pause containers, so it must never be reachable from another machine.
func CheckSafeToRun(demoMode bool, addr string) error {
	if !demoMode {
		return errors.New("demo-api only runs in demo mode: set DEMO_MODE=true")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("demo-api must listen on loopback only (e.g. 127.0.0.1:8090), got %q", addr)
	}
	return nil
}
