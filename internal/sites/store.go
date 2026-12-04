// Package sites manages an app's fixed pickup points: restaurants, dark
// stores, warehouses. A job's pickup can be a site instead of coordinates,
// so a platform's backend sends "order from site X to this customer".
package sites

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

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
)

// Errors.
var (
	ErrNotFound  = errors.New("sites: not found")
	ErrDuplicate = errors.New("sites: externalId already used in this app")
	ErrInvalid   = errors.New("sites: invalid input")
)

// Site is one fixed pickup point of an app.
type Site struct {
	ID         string     `json:"id"`
	AppID      string     `json:"-"`
	ExternalID string     `json:"externalId,omitempty"`
	Name       string     `json:"name"`
	Address    string     `json:"address,omitempty"`
	Location   geo.LatLng `json:"-"`
	RegionID   string     `json:"regionId"`
	Active     bool       `json:"active"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

// Stats are a site's recent jobs.
type Stats struct {
	JobsToday int `json:"jobsToday"` // created in the last 24 h
	OpenJobs  int `json:"openJobs"`  // not yet delivered, cancelled or unassigned
}

// New is the input for creating a site.
type New struct {
	ExternalID string
	Name       string
	Address    string
	Location   geo.LatLng
}

// Patch changes some fields of a site; nil fields are kept.
type Patch struct {
	Name     *string
	Address  *string
	Location *geo.LatLng
	Active   *bool
}

// Store keeps sites in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
	area geo.BBox
}

// NewStore returns a store accepting sites inside area (the service area).
func NewStore(pool *pgxpool.Pool, area geo.BBox) *Store { return &Store{pool: pool, area: area} }

const cols = `id, app_id, coalesce(external_id, ''), name, address, lat, lng, region_id, active, created_at, updated_at`

func scan(row pgx.Row) (Site, error) {
	var s Site
	err := row.Scan(&s.ID, &s.AppID, &s.ExternalID, &s.Name, &s.Address, &s.Location.Lat, &s.Location.Lng,
		&s.RegionID, &s.Active, &s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Site{}, ErrNotFound
	}
	return s, err
}

func (st *Store) checkName(name string) error {
	if name == "" || len(name) > 100 {
		return fmt.Errorf("%w: name must be 1–100 characters", ErrInvalid)
	}
	return nil
}

func (st *Store) region(p geo.LatLng) (string, error) {
	if !st.area.Contains(p) {
		return "", fmt.Errorf("%w: location must be inside the service area (Bengaluru)", ErrInvalid)
	}
	r, err := geo.RegionOf(p)
	if err != nil {
		return "", fmt.Errorf("%w: invalid location", ErrInvalid)
	}
	return string(r), nil
}

// Create adds a site to an app.
func (st *Store) Create(ctx context.Context, appID string, in New) (Site, error) {
	in.Name, in.Address, in.ExternalID = strings.TrimSpace(in.Name), strings.TrimSpace(in.Address), strings.TrimSpace(in.ExternalID)
	if err := st.checkName(in.Name); err != nil {
		return Site{}, err
	}
	if len(in.Address) > 300 || len(in.ExternalID) > 100 {
		return Site{}, fmt.Errorf("%w: address or externalId too long", ErrInvalid)
	}
	region, err := st.region(in.Location)
	if err != nil {
		return Site{}, err
	}
	s, err := scan(st.pool.QueryRow(ctx, `INSERT INTO sites (id, app_id, external_id, name, address, lat, lng, region_id)
		VALUES ($1, $2, nullif($3, ''), $4, $5, $6, $7, $8) RETURNING `+cols,
		"site_"+randomString(12), appID, in.ExternalID, in.Name, in.Address, in.Location.Lat, in.Location.Lng, region))
	if isUnique(err) {
		return Site{}, ErrDuplicate
	}
	return s, err
}

// Get returns a site of an app.
func (st *Store) Get(ctx context.Context, appID, id string) (Site, error) {
	return scan(st.pool.QueryRow(ctx, `SELECT `+cols+` FROM sites WHERE id = $1 AND app_id = $2`, id, appID))
}

// List returns an app's sites, oldest first, with their recent job counts.
func (st *Store) List(ctx context.Context, appID string, includeArchived bool) ([]Site, map[string]Stats, error) {
	rows, err := st.pool.Query(ctx, `SELECT `+cols+` FROM sites
		WHERE app_id = $1 AND (active OR $2) ORDER BY created_at, id`, appID, includeArchived)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Site, error) { return scan(r) })
	if err != nil {
		return nil, nil, err
	}
	stats := make(map[string]Stats, len(list))
	rows, err = st.pool.Query(ctx, `SELECT site_id,
			count(*) FILTER (WHERE created_at > now() - interval '24 hours'),
			count(*) FILTER (WHERE status NOT IN ('DELIVERED', 'CANCELLED', 'UNASSIGNED'))
		FROM jobs WHERE app_id = $1 AND site_id IS NOT NULL
		  AND (created_at > now() - interval '24 hours' OR status NOT IN ('DELIVERED', 'CANCELLED', 'UNASSIGNED'))
		GROUP BY site_id`, appID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var s Stats
		if err := rows.Scan(&id, &s.JobsToday, &s.OpenJobs); err != nil {
			return nil, nil, err
		}
		stats[id] = s
	}
	return list, stats, rows.Err()
}

// Update applies a patch. Moving a site does not move jobs already created.
func (st *Store) Update(ctx context.Context, appID, id string, p Patch) (Site, error) {
	cur, err := st.Get(ctx, appID, id)
	if err != nil {
		return Site{}, err
	}
	if p.Name != nil {
		cur.Name = strings.TrimSpace(*p.Name)
		if err := st.checkName(cur.Name); err != nil {
			return Site{}, err
		}
	}
	if p.Address != nil {
		cur.Address = strings.TrimSpace(*p.Address)
		if len(cur.Address) > 300 {
			return Site{}, fmt.Errorf("%w: address too long", ErrInvalid)
		}
	}
	if p.Location != nil {
		if cur.RegionID, err = st.region(*p.Location); err != nil {
			return Site{}, err
		}
		cur.Location = *p.Location
	}
	if p.Active != nil {
		cur.Active = *p.Active
	}
	return scan(st.pool.QueryRow(ctx, `UPDATE sites
		SET name = $3, address = $4, lat = $5, lng = $6, region_id = $7, active = $8, updated_at = now()
		WHERE id = $1 AND app_id = $2 RETURNING `+cols,
		id, appID, cur.Name, cur.Address, cur.Location.Lat, cur.Location.Lng, cur.RegionID, cur.Active))
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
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
