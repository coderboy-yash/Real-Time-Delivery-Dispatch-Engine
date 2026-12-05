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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var errShuttingDown = errors.New("server shutting down")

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
	hub       *Hub
	sim       SimulatorControl // nil: simulator controls disabled
	jobs      *JobsProxy       // nil: job controls disabled
	cluster   *Cluster         // nil: failure demos disabled
	clients   *Clients         // nil: clients view disabled
	cond      *Conditions      // nil: conditions control disabled
	// shutdown is cancelled when the HTTP server shuts down. WebSocket
	// connections are long-lived and http.Server.Shutdown does not wait for
	// or close them, so each one watches this context and closes itself.
	shutdown context.Context
}

// Options configures a Server.
type Options struct {
	Version    string
	Heartbeat  time.Duration    // default 1s
	Hub        *Hub             // live messages to broadcast (default: empty hub)
	Simulator  SimulatorControl // optional
	Jobs       *JobsProxy       // optional
	Cluster    *Cluster         // optional
	Clients    *Clients         // optional: operator's view of client platforms
	Conditions *Conditions      // optional: rain / traffic setting
}

// SimulatorControl changes the simulated fleet.
type SimulatorControl interface {
	SetRiders(ctx context.Context, count int, seed uint64) (*SimStatus, error)
	SetJobsPerMinute(ctx context.Context, perMinute int) (*SimStatus, error)
}

// New returns a Server. shutdown must be cancelled when the service stops.
func New(shutdown context.Context, log *slog.Logger, opts Options) *Server {
	if opts.Heartbeat <= 0 {
		opts.Heartbeat = time.Second
	}
	if opts.Hub == nil {
		opts.Hub = NewHub()
	}
	return &Server{
		log:       log,
		version:   opts.Version,
		startedAt: time.Now().UTC(),
		heartbeat: opts.Heartbeat,
		hub:       opts.Hub,
		sim:       opts.Simulator,
		jobs:      opts.Jobs,
		cluster:   opts.Cluster,
		clients:   opts.Clients,
		cond:      opts.Conditions,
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
	mux.HandleFunc("POST /api/simulator", s.handleSetSimulator)
	mux.HandleFunc("POST /api/simulator/jobs-rate", s.handleJobsRate)
	mux.HandleFunc("GET /api/partner/fleet", s.handlePartnerFleet)
	mux.HandleFunc("POST /api/partner/fleet", s.handlePartnerFleet)
	mux.HandleFunc("POST /api/jobs", s.handleCreateJob)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)
	mux.HandleFunc("POST /api/dispatch/{id}/{action}", s.handleDispatchSignal)
	mux.HandleFunc("GET /api/conditions", s.handleGetConditions)
	mux.HandleFunc("POST /api/conditions", s.handleSetConditions)
	mux.HandleFunc("GET /api/clients", s.handleClients)
	mux.HandleFunc("GET /api/clients/{id}", s.handleClient)
	mux.HandleFunc("GET /api/clients/{id}/jobs/{job}", s.handleClientJob)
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
	// Shutdown is checked by the loop BETWEEN writes, never by cancelling a
	// write's context: in this library a cancelled write also drops the
	// connection, and the browser would not get the "going away" close.
	s.log.Info("ui connected", "remote", r.RemoteAddr)
	err = s.stream(clientGone, conn)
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

	sub, leave := s.hub.Subscribe()
	defer leave()

	ticker := time.NewTicker(s.heartbeat)
	defer ticker.Stop()
	for {
		if s.shutdown.Err() != nil {
			return errShuttingDown
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.shutdown.Done():
			return errShuttingDown
		case <-sub.notify:
			for _, msg := range sub.take() {
				if err := s.send(ctx, conn, msg.Type, msg.Data); err != nil {
					return err
				}
			}
		case now := <-ticker.C:
			if err := s.send(ctx, conn, "heartbeat", Heartbeat{ServerTime: now.UTC()}); err != nil {
				return err
			}
		}
	}
}

// handleSetSimulator changes the number of simulated riders.
//
// CSRF protection: any website open in the user's browser could send a
// POST to localhost. Requiring a JSON content type forces browsers to ask
// permission first (a CORS preflight), which we never grant; and if the
// browser sends an Origin, it must be the demo UI.
func (s *Server) handleSetSimulator(w http.ResponseWriter, r *http.Request) {
	if !allowedOrigin(r.Header.Get("Origin")) || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.sim == nil {
		http.Error(w, "simulator control not configured", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Count int    `json:"count"`
		Seed  uint64 `json:"seed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	status, err := s.sim.SetRiders(r.Context(), req.Count, req.Seed)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

func (s *Server) handleJobsRate(w http.ResponseWriter, r *http.Request) {
	if !s.writeAllowed(w, r) {
		return
	}
	if s.sim == nil {
		http.Error(w, "simulator control not configured", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		PerMinute int `json:"perMinute"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	status, err := s.sim.SetJobsPerMinute(r.Context(), req.PerMinute)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	if !s.writeAllowed(w, r) || !s.jobsConfigured(w) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		http.Error(w, "body too large", http.StatusBadRequest)
		return
	}
	body, err = consoleJob(body)
	if err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	s.forward(w, r, http.MethodPost, "/v1/jobs", body)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	if !s.jobsConfigured(w) {
		return
	}
	s.forward(w, r, http.MethodGet, "/v1/jobs/"+url.PathEscape(r.PathValue("id")), nil)
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	if !s.writeAllowed(w, r) || !s.jobsConfigured(w) {
		return
	}
	s.forward(w, r, http.MethodPost, "/v1/jobs/"+url.PathEscape(r.PathValue("id"))+"/cancel", []byte("{}"))
}

// handleDispatchSignal runs a failure demo: kill, pause or resume a
// dispatch instance.
func (s *Server) handleDispatchSignal(w http.ResponseWriter, r *http.Request) {
	if !s.writeAllowed(w, r) {
		return
	}
	if s.cluster == nil {
		http.Error(w, "failure demos not configured", http.StatusServiceUnavailable)
		return
	}
	id, action := r.PathValue("id"), r.PathValue("action")
	if err := s.cluster.Signal(r.Context(), id, action); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	s.log.Warn("failure demo", "instance", id, "action", action)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *Server) forward(w http.ResponseWriter, r *http.Request, method, path string, body []byte) {
	status, out, err := s.jobs.Do(r.Context(), method, path, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

func (s *Server) jobsConfigured(w http.ResponseWriter) bool {
	if s.jobs == nil {
		http.Error(w, "jobs API not configured", http.StatusServiceUnavailable)
		return false
	}
	return true
}

// writeAllowed applies the CSRF rules (see handleSetSimulator) to any
// state-changing request.
// FleetProxy forwards Partner Console fleet requests to the simulator.
type FleetProxy interface {
	Fleet(ctx context.Context, method, authorization string, body io.Reader) (int, []byte, error)
}

// handlePartnerFleet lets a platform run simulated riders as its OWN agents
// (Partner Console → Agents → Simulate). The app's secret key is passed
// through; the simulator provisions agents with it via the public API.
func (s *Server) handlePartnerFleet(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !s.writeAllowed(w, r) {
		return
	}
	proxy, ok := s.sim.(FleetProxy)
	if !ok {
		http.Error(w, "simulator control not configured", http.StatusServiceUnavailable)
		return
	}
	var body io.Reader
	if r.Method == http.MethodPost {
		body = http.MaxBytesReader(w, r.Body, 1024)
	}
	code, out, err := proxy.Fleet(r.Context(), r.Method, r.Header.Get("Authorization"), body)
	if err != nil {
		http.Error(w, "simulator not running", http.StatusServiceUnavailable)
		return
	}
	if code == http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(code)
	_, _ = w.Write(out)
}

func (s *Server) writeAllowed(w http.ResponseWriter, r *http.Request) bool {
	if !allowedOrigin(r.Header.Get("Origin")) || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func allowedOrigin(origin string) bool {
	switch origin {
	case "", "http://localhost:5173", "http://127.0.0.1:5173":
		return true
	}
	return false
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
