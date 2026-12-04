package simulator

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"sync"
)

// SandboxAppID is the demo app whose fleet the ops console controls.
const SandboxAppID = "app_sandbox"

// AppFleet is one app's simulated fleet.
type AppFleet struct {
	AppID   string `json:"appId"`
	AppName string `json:"appName"`
	Status
}

// ManagerStatus is the sandbox fleet's status (what the ops console reads)
// plus every app fleet.
type ManagerStatus struct {
	Status
	TotalRunning int        `json:"totalRunning"`
	MaxRiders    int        `json:"maxRiders"`
	Fleets       []AppFleet `json:"fleets"`
}

// ErrOverCapacity: the request would take all fleets past MaxRiders.
var ErrOverCapacity = errors.New("simulator: over capacity")

// Manager runs one fleet per app: the sandbox fleet, and fleets that
// platforms start for their own agents from the Partner Console. All fleets
// share the gateway connections, the router, and the MaxRiders cap.
type Manager struct {
	base    Options // Agents and Jobs are set per fleet
	apiURL  string
	newApp  func(apiKey string) appClient
	sandbox *Fleet

	mu      sync.Mutex
	ctx     context.Context
	fleets  map[string]*managedFleet // appID -> generated fleet
	drivers map[string]*DriverFleet  // appID -> the platform's own on-shift drivers
}

type managedFleet struct {
	name  string
	fleet *Fleet
}

// appClient is what the manager needs from the platform API for one app.
type appClient interface {
	AgentSource
	App(ctx context.Context) (id, name string, err error)
}

// NewManager returns a manager whose sandbox fleet uses sandboxKey. apiURL
// is the public API (agents and jobs are created through it).
func NewManager(base Options, apiURL, sandboxKey string) *Manager {
	m := &Manager{base: base, apiURL: apiURL, fleets: map[string]*managedFleet{}, drivers: map[string]*DriverFleet{}}
	m.newApp = func(key string) appClient { return NewAgentsClient(apiURL, key) }
	opts := base
	opts.Agents = NewAgentsClient(apiURL, sandboxKey)
	opts.Jobs = NewJobsClient(apiURL, sandboxKey)
	m.sandbox = NewFleet(opts)
	m.fleets[SandboxAppID] = &managedFleet{name: "Sandbox", fleet: m.sandbox}
	return m
}

// Sandbox returns the sandbox fleet.
func (m *Manager) Sandbox() *Fleet { return m.sandbox }

// Run runs every fleet until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) error {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	go func() { _ = m.sandbox.RunJobs(ctx) }()
	return m.sandbox.Run(ctx)
}

// SetSandbox sets the sandbox fleet size (ops console).
func (m *Manager) SetSandbox(count int, seed uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCap(SandboxAppID, count); err != nil {
		return err
	}
	m.sandbox.SetTarget(count, seed)
	return nil
}

// SetAppFleet starts, resizes or stops the fleet of the app that owns
// apiKey, and sets its automatic order rate. It returns that fleet.
func (m *Manager) SetAppFleet(ctx context.Context, apiKey string, count, jobsPerMinute int) (AppFleet, error) {
	client := m.newApp(apiKey)
	appID, name, err := client.App(ctx)
	if err != nil {
		return AppFleet{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil {
		return AppFleet{}, errors.New("simulator: not running")
	}
	if err := m.checkCap(appID, count); err != nil {
		return AppFleet{}, err
	}
	mf, ok := m.fleets[appID]
	if !ok {
		opts := m.base
		opts.Agents = client
		opts.Jobs = NewJobsClient(m.apiURL, apiKey)
		mf = &managedFleet{name: name, fleet: NewFleet(opts)}
		m.fleets[appID] = mf
		go func() { _ = mf.fleet.Run(m.ctx) }()
		go func() { _ = mf.fleet.RunJobs(m.ctx) }()
	}
	mf.fleet.SetTarget(count, seedFor(appID))
	mf.fleet.SetJobsPerMinute(jobsPerMinute)
	return AppFleet{AppID: appID, AppName: mf.name, Status: mf.fleet.Status()}, nil
}

// SetAppDrivers makes exactly these drivers of the app that owns apiKey ride
// (the drivers its operators put on shift, with the tokens its backend
// issued). Drivers already riding keep their session.
func (m *Manager) SetAppDrivers(ctx context.Context, apiKey string, creds []Credential) (AppFleet, error) {
	appID, name, err := m.newApp(apiKey).App(ctx)
	if err != nil {
		return AppFleet{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil {
		return AppFleet{}, errors.New("simulator: not running")
	}
	if err := m.checkCap(appID+"#drivers", len(creds)); err != nil {
		return AppFleet{}, err
	}
	d, ok := m.drivers[appID]
	if !ok {
		d = newDriverFleet(m.ctx, m.base, m.base.Log)
		m.drivers[appID] = d
	}
	d.Set(creds)
	return AppFleet{AppID: appID, AppName: name, Status: d.Status()}, nil
}

// AppFleetFor returns the fleet of the app that owns apiKey.
func (m *Manager) AppFleetFor(ctx context.Context, apiKey string) (AppFleet, error) {
	appID, name, err := m.newApp(apiKey).App(ctx)
	if err != nil {
		return AppFleet{}, err
	}
	f := m.AppFleet(appID)
	if f.AppName == "" {
		f.AppName = name
	}
	return f, nil
}

// AppFleet returns one app's fleet status (zero if it never ran).
func (m *Manager) AppFleet(appID string) AppFleet {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mf, ok := m.fleets[appID]; ok {
		return AppFleet{AppID: appID, AppName: mf.name, Status: mf.fleet.Status()}
	}
	return AppFleet{AppID: appID}
}

// Status reports every fleet.
func (m *Manager) Status() ManagerStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := ManagerStatus{Status: m.sandbox.Status(), MaxRiders: MaxRiders}
	for id, mf := range m.fleets {
		st := mf.fleet.Status()
		out.TotalRunning += st.Running
		out.Fleets = append(out.Fleets, AppFleet{AppID: id, AppName: mf.name, Status: st})
	}
	for id, d := range m.drivers {
		st := d.Status()
		out.TotalRunning += st.Running
		out.Fleets = append(out.Fleets, AppFleet{AppID: id, AppName: "own drivers", Status: st})
	}
	sort.Slice(out.Fleets, func(i, j int) bool { return out.Fleets[i].AppID < out.Fleets[j].AppID })
	return out
}

// checkCap: all fleets' targets together may not exceed MaxRiders.
// Caller holds m.mu.
func (m *Manager) checkCap(appID string, count int) error {
	if count < 0 {
		return fmt.Errorf("%w: count must be ≥ 0", ErrOverCapacity)
	}
	others := 0
	for id, mf := range m.fleets {
		if id != appID {
			others += mf.fleet.Status().Target
		}
	}
	for id, d := range m.drivers {
		if id+"#drivers" != appID {
			others += d.Status().Running
		}
	}
	if others+count > MaxRiders {
		return fmt.Errorf("%w: the simulator runs at most %d riders across all apps; %d are free",
			ErrOverCapacity, MaxRiders, max(0, MaxRiders-others))
	}
	return nil
}

// seedFor gives each app a stable seed, so its fleet starts the same way.
func seedFor(appID string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(appID))
	return h.Sum64() | 1
}
