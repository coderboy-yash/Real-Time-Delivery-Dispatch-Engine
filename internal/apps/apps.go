// Package apps manages the platforms that integrate Dispatch Engine and
// their API keys.
//
// Stripe-style keys:
//
//	sk_test_...  secret: server-side only (create jobs, manage agents, sites)
//	pk_test_...  publishable: safe in a browser, but only works together
//	             with a short-lived per-job tracking token
//
// Keys are shown once, at creation. Only their SHA-256 hash is stored.
package apps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Key kinds.
const (
	Secret      = "secret"
	Publishable = "publishable"
)

// App kinds.
const (
	KindDelivery = "delivery"
	KindRides    = "rides"
)

// SandboxAppID is the local development app (created by the migration).
const SandboxAppID = "app_sandbox"

// DevSandboxKey is the sandbox app's secret key in local development, so the
// ops console and simulator work out of the box. It is created at startup
// from configuration (DISPATCH_SANDBOX_KEY) — never use it outside a laptop.
const DevSandboxKey = "sk_test_sandbox_local_development_only"

// Errors.
var (
	ErrInvalidKey = errors.New("apps: invalid or revoked API key")
	ErrNotFound   = errors.New("apps: not found")
)

// App is one integrating platform.
type App struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"createdAt"`
}

// Caller is who made an API request: the app and which kind of key.
type Caller struct {
	App     App
	KeyID   string
	KeyKind string
}

// NewKeys are the raw keys of a new app. Shown to the user exactly once.
type NewKeys struct {
	Secret      string `json:"secretKey"`
	Publishable string `json:"publishableKey"`
}

// Store reads and writes apps and keys.
type Store struct {
	pool *pgxpool.Pool

	// Authenticating every request against PostgreSQL would add a query to
	// each call; valid keys are cached briefly. Revocation takes effect
	// within cacheTTL.
	mu    sync.Mutex
	cache map[[32]byte]cached
}

type cached struct {
	caller Caller
	until  time.Time
}

const cacheTTL = 30 * time.Second

// NewStore wraps a pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, cache: make(map[[32]byte]cached)}
}

// Create registers an app and issues its first secret and publishable keys.
func (s *Store) Create(ctx context.Context, name, kind string) (App, NewKeys, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return App{}, NewKeys{}, errors.New("apps: name must be 1–80 characters")
	}
	if kind == "" {
		kind = KindDelivery
	}
	if kind != KindDelivery && kind != KindRides {
		return App{}, NewKeys{}, fmt.Errorf("apps: kind must be %q or %q", KindDelivery, KindRides)
	}

	app := App{ID: "app_" + randomString(16), Name: name, Kind: kind}
	keys := NewKeys{Secret: "sk_test_" + randomString(32), Publishable: "pk_test_" + randomString(32)}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO apps (id, name, kind) VALUES ($1, $2, $3) RETURNING created_at`,
			app.ID, app.Name, app.Kind).Scan(&app.CreatedAt); err != nil {
			return err
		}
		if err := insertKey(ctx, tx, app.ID, Secret, keys.Secret); err != nil {
			return err
		}
		return insertKey(ctx, tx, app.ID, Publishable, keys.Publishable)
	})
	return app, keys, err
}

// EnsureKey makes sure a specific raw key exists for an app. Used only to
// seed the local sandbox app with a known development key.
func (s *Store) EnsureKey(ctx context.Context, appID, kind, raw string) error {
	h := sha256.Sum256([]byte(raw))
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM api_keys WHERE hash = $1)`, h[:]).Scan(&exists); err != nil || exists {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return insertKey(ctx, tx, appID, kind, raw) })
}

func insertKey(ctx context.Context, tx pgx.Tx, appID, kind, raw string) error {
	h := sha256.Sum256([]byte(raw))
	prefix := raw[:min(len(raw), 12)]
	_, err := tx.Exec(ctx, `INSERT INTO api_keys (id, app_id, kind, hash, prefix) VALUES ($1, $2, $3, $4, $5)`,
		"key_"+randomString(16), appID, kind, h[:], prefix)
	return err
}

// Authenticate resolves a raw API key to its app. ErrInvalidKey for unknown
// or revoked keys.
func (s *Store) Authenticate(ctx context.Context, raw string) (Caller, error) {
	if !strings.HasPrefix(raw, "sk_") && !strings.HasPrefix(raw, "pk_") {
		return Caller{}, ErrInvalidKey
	}
	h := sha256.Sum256([]byte(raw))

	s.mu.Lock()
	if c, ok := s.cache[h]; ok && time.Now().Before(c.until) {
		s.mu.Unlock()
		return c.caller, nil
	}
	s.mu.Unlock()

	var c Caller
	err := s.pool.QueryRow(ctx, `
		SELECT k.id, k.kind, a.id, a.name, a.kind, a.created_at
		FROM api_keys k JOIN apps a ON a.id = k.app_id
		WHERE k.hash = $1 AND k.revoked_at IS NULL`, h[:]).
		Scan(&c.KeyID, &c.KeyKind, &c.App.ID, &c.App.Name, &c.App.Kind, &c.App.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Caller{}, ErrInvalidKey
	}
	if err != nil {
		return Caller{}, err
	}

	s.mu.Lock()
	s.cache[h] = cached{caller: c, until: time.Now().Add(cacheTTL)}
	s.mu.Unlock()
	return c, nil
}

// Get returns an app by ID.
func (s *Store) Get(ctx context.Context, id string) (App, error) {
	var a App
	err := s.pool.QueryRow(ctx, `SELECT id, name, kind, created_at FROM apps WHERE id = $1`, id).
		Scan(&a.ID, &a.Name, &a.Kind, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return App{}, ErrNotFound
	}
	return a, err
}

// KeyInfo describes a key without revealing it.
type KeyInfo struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Prefix    string     `json:"prefix"`
	CreatedAt time.Time  `json:"createdAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}

// Keys lists an app's keys (prefixes only).
func (s *Store) Keys(ctx context.Context, appID string) ([]KeyInfo, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, kind, prefix, created_at, revoked_at FROM api_keys
		WHERE app_id = $1 ORDER BY created_at`, appID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (KeyInfo, error) {
		var k KeyInfo
		return k, r.Scan(&k.ID, &k.Kind, &k.Prefix, &k.CreatedAt, &k.RevokedAt)
	})
}

// Revoke disables a key of the app. Effective everywhere within cacheTTL.
func (s *Store) Revoke(ctx context.Context, appID, keyID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE api_keys SET revoked_at = now()
		WHERE id = $1 AND app_id = $2 AND revoked_at IS NULL`, keyID, appID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	s.mu.Lock()
	clear(s.cache) // drop cached authentications so revocation is immediate here
	s.mu.Unlock()
	return nil
}

const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// randomString returns n characters from a cryptographically secure source.
func randomString(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(alphabet)))
	for i := range b {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err) // the OS random source failing is not recoverable
		}
		b[i] = alphabet[v.Int64()]
	}
	return string(b)
}
