package agents

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/valkey-io/valkey-go"
)

// Valkey keys shared with the gateway and dispatch.
const (
	// KeyInactive is the deny-list of deactivated agents: the gateway refuses
	// their tokens and dispatch never offers them jobs.
	KeyInactive = "agents:inactive"
	// KickPrefix + agentID is published on deactivation; the gateway holding
	// that agent's stream disconnects it at once.
	KickPrefix = "agentkick:"
)

// Vehicles an agent can use (also the routing profile in a later step).
var Vehicles = []string{"bicycle", "bike", "scooter", "car"}

// Errors.
var (
	ErrNotFound  = errors.New("agents: not found")
	ErrDuplicate = errors.New("agents: external_id already used in this app")
	ErrInvalid   = errors.New("agents: invalid input")
)

// Agent is one rider of an app.
type Agent struct {
	ID            string     `json:"id"`
	AppID         string     `json:"-"`
	ExternalID    string     `json:"externalId,omitempty"`
	Name          string     `json:"name"`
	Phone         string     `json:"phone,omitempty"`
	Vehicle       string     `json:"vehicle"`
	Active        bool       `json:"active"`
	CreatedAt     time.Time  `json:"createdAt"`
	DeactivatedAt *time.Time `json:"deactivatedAt,omitempty"`
}

// New is the input for creating an agent.
type New struct {
	ExternalID string `json:"externalId"`
	Name       string `json:"name"`
	Phone      string `json:"phone"`
	Vehicle    string `json:"vehicle"`
}

func (n *New) validate() error {
	n.Name, n.ExternalID, n.Phone = strings.TrimSpace(n.Name), strings.TrimSpace(n.ExternalID), strings.TrimSpace(n.Phone)
	if n.Vehicle == "" {
		n.Vehicle = "bike"
	}
	switch {
	case n.Name == "" || len(n.Name) > 80:
		return fmt.Errorf("%w: name must be 1–80 characters", ErrInvalid)
	case len(n.ExternalID) > 100 || len(n.Phone) > 30:
		return fmt.Errorf("%w: externalId or phone too long", ErrInvalid)
	case !contains(Vehicles, n.Vehicle):
		return fmt.Errorf("%w: vehicle must be one of %v", ErrInvalid, Vehicles)
	}
	return nil
}

// Store manages agents. Writes to Valkey keep the deny-list in step.
type Store struct {
	pool   *pgxpool.Pool
	valkey valkey.Client
	secret []byte
	ttl    time.Duration
}

// NewStore returns a store that issues tokens signed with secret.
func NewStore(pool *pgxpool.Pool, vk valkey.Client, secret []byte) *Store {
	return &Store{pool: pool, valkey: vk, secret: secret, ttl: DefaultTokenTTL}
}

const cols = `id, app_id, coalesce(external_id, ''), name, phone, vehicle, active, created_at, deactivated_at`

func scan(row pgx.Row) (Agent, error) {
	var a Agent
	err := row.Scan(&a.ID, &a.AppID, &a.ExternalID, &a.Name, &a.Phone, &a.Vehicle, &a.Active, &a.CreatedAt, &a.DeactivatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Agent{}, ErrNotFound
	}
	return a, err
}

// Create adds an agent to an app and returns it with a login token.
func (s *Store) Create(ctx context.Context, appID string, in New) (Agent, string, error) {
	if err := in.validate(); err != nil {
		return Agent{}, "", err
	}
	a, err := scan(s.pool.QueryRow(ctx, `INSERT INTO agents (id, app_id, external_id, name, phone, vehicle)
		VALUES ($1, $2, nullif($3, ''), $4, $5, $6) RETURNING `+cols,
		"agt_"+randomString(14), appID, in.ExternalID, in.Name, in.Phone, in.Vehicle))
	if isUnique(err) {
		return Agent{}, "", ErrDuplicate
	}
	if err != nil {
		return Agent{}, "", err
	}
	return a, s.Token(a), nil
}

// Upsert creates or updates agents by externalId in one call (imports, or a
// fleet that already has its own IDs) and returns each with a fresh token.
func (s *Store) Upsert(ctx context.Context, appID string, in []New) ([]Agent, []string, error) {
	out := make([]Agent, 0, len(in))
	tokens := make([]string, 0, len(in))
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for i := range in {
			n := in[i]
			if err := n.validate(); err != nil {
				return fmt.Errorf("agent %d: %w", i, err)
			}
			if n.ExternalID == "" {
				return fmt.Errorf("agent %d: %w: externalId is required for bulk upsert", i, ErrInvalid)
			}
			a, err := scan(tx.QueryRow(ctx, `INSERT INTO agents (id, app_id, external_id, name, phone, vehicle)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (app_id, external_id) DO UPDATE
				  SET name = EXCLUDED.name, phone = EXCLUDED.phone, vehicle = EXCLUDED.vehicle
				RETURNING `+cols,
				"agt_"+randomString(14), appID, n.ExternalID, n.Name, n.Phone, n.Vehicle))
			if err != nil {
				return err
			}
			out = append(out, a)
			tokens = append(tokens, s.Token(a))
		}
		return nil
	})
	return out, tokens, err
}

// Token issues a fresh login token for an agent.
func (s *Store) Token(a Agent) string {
	return Sign(s.secret, a.AppID, a.ID, s.ttl, time.Now())
}

// Get returns an agent of an app.
func (s *Store) Get(ctx context.Context, appID, id string) (Agent, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM agents WHERE id = $1 AND app_id = $2`, id, appID))
}

// List returns an app's agents, oldest first.
func (s *Store) List(ctx context.Context, appID string) ([]Agent, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM agents WHERE app_id = $1 ORDER BY created_at, id`, appID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Agent, error) { return scan(r) })
}

// SetActive activates or deactivates an agent. Deactivation is immediate:
// the agent joins the deny-list (no new connections, no new offers) and its
// open connection is told to close.
func (s *Store) SetActive(ctx context.Context, appID, id string, active bool) (Agent, error) {
	a, err := scan(s.pool.QueryRow(ctx, `UPDATE agents
		SET active = $3, deactivated_at = CASE WHEN $3 THEN NULL ELSE now() END
		WHERE id = $1 AND app_id = $2 RETURNING `+cols, id, appID, active))
	if err != nil {
		return Agent{}, err
	}
	if active {
		err = s.valkey.Do(ctx, s.valkey.B().Srem().Key(KeyInactive).Member(id).Build()).Error()
	} else {
		err = s.valkey.Do(ctx, s.valkey.B().Sadd().Key(KeyInactive).Member(id).Build()).Error()
		if err == nil {
			err = s.valkey.Do(ctx, s.valkey.B().Publish().Channel(KickPrefix+id).Message("deactivated").Build()).Error()
		}
	}
	return a, err
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

func randomString(n int) string {
	b := make([]byte, n)
	m := big.NewInt(int64(len(alphabet)))
	for i := range b {
		v, err := rand.Int(rand.Reader, m)
		if err != nil {
			panic(err)
		}
		b[i] = alphabet[v.Int64()]
	}
	return string(b)
}

// DenyList answers "was this agent deactivated?" from Valkey, for the
// gateway (on connect) without a database round-trip.
type DenyList struct{ client valkey.Client }

// NewDenyList reads the deny-list in vk.
func NewDenyList(vk valkey.Client) DenyList { return DenyList{client: vk} }

// IsInactive reports whether the agent is deactivated.
func (d DenyList) IsInactive(ctx context.Context, agentID string) (bool, error) {
	return d.client.Do(ctx, d.client.B().Sismember().Key(KeyInactive).Member(agentID).Build()).AsBool()
}
