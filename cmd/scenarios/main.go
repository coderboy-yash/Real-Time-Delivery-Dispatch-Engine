// Command scenarios drives the LIVE local stack (make dev) through real-life
// situations and load, then checks the rules that must never break, and
// prints a pass/fail report. Run it with `make scenarios`.
//
// It uses only the public APIs (as a platform would), the simulator's
// control API (to put riders on the road) and read-only SQL for the final
// invariants.
//
// Settings: API (http://127.0.0.1:8080), SIMULATOR (http://127.0.0.1:8091),
// DATABASE_URL (local compose), RIDERS (300), ORDERS (300), CONCURRENCY (40).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/apps"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/config"
)

var (
	api, sim string
	client   = &http.Client{Timeout: 15 * time.Second}
	results  []result
)

type result struct {
	name, detail string
	ok           bool
}

func check(name string, ok bool, format string, a ...any) {
	results = append(results, result{name, fmt.Sprintf(format, a...), ok})
	mark := "PASS"
	if !ok {
		mark = "FAIL"
	}
	fmt.Printf("  [%s] %s — %s\n", mark, name, fmt.Sprintf(format, a...))
}

func main() {
	env := config.FromOS()
	api = env.String("API", "http://127.0.0.1:8080")
	sim = env.String("SIMULATOR", "http://127.0.0.1:8091")
	dsn := env.String("DATABASE_URL", "postgres://dispatch:dispatch@127.0.0.1:15432/dispatch?sslmode=disable")
	riders := env.Int("RIDERS", 300)
	orders := env.Int("ORDERS", 300)
	conc := env.Int("CONCURRENCY", 40)
	if err := env.Err(); err != nil {
		fail(err)
	}
	ctx := context.Background()
	key := apps.DevSandboxKey
	started := time.Now()

	fmt.Printf("\nRiders: putting %d sandbox riders on the road\n", riders)
	startFleet(riders)

	fmt.Println("\n1. Retry storm: 50 identical requests at once, one Idempotency-Key")
	retryStorm(key)

	fmt.Println("\n2. A rider vanishes after accepting (phone dies)")
	riderVanishes(key)

	fmt.Println("\n3. Cancel races")
	cancelRaces(key)

	fmt.Println("\n4. Bursts: dark-store quotes and customers watching one order")
	bursts(key)

	fmt.Println("\n5. Two platforms at once (BiteRush and OrderNow), each with its own riders")
	twoPlatforms()

	fmt.Printf("\n6. Lunch rush: %d orders fired %d at a time at %d riders\n", orders, conc, riders)
	lunchRush(ctx, key, riders, orders, conc)

	fmt.Println("\n7. Invariants in the database")
	invariants(ctx, dsn, started)

	failed := 0
	for _, r := range results {
		if !r.ok {
			failed++
		}
	}
	fmt.Printf("\n%d checks, %d failed (%.0fs)\n", len(results), failed, time.Since(started).Seconds())
	_, _ = do("POST", sim+"/riders", "", map[string]any{"count": 0}, nil) // leave the sandbox quiet
	if failed > 0 {
		os.Exit(1)
	}
}

// ---- 1. Lunch rush ---------------------------------------------------------------------

func startFleet(riders int) {
	if _, err := do("POST", sim+"/riders", "", map[string]any{"count": riders}, nil); err != nil {
		fail(fmt.Errorf("simulator: %w (is make dev running?)", err))
	}
	online := waitFor(90*time.Second, func() (int, bool) {
		var st struct{ Running int }
		_, _ = do("GET", sim+"/status", "", nil, &st)
		return st.Running, st.Running >= riders
	})
	fmt.Printf("  %d riders online; letting them report positions…\n", online)
	time.Sleep(8 * time.Second)
}

func lunchRush(ctx context.Context, key string, riders, orders, conc int) {
	_ = ctx
	rng := rand.New(rand.NewPCG(7, 11))
	type created struct {
		id      string
		latency time.Duration
		status  int
	}
	out := make([]created, orders)
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := range orders {
		pickup := point(rng)
		drop := near(rng, pickup)
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			var job struct{ ID string }
			start := time.Now()
			code, _ := doStatus("POST", api+"/v1/jobs", key, map[string]any{"pickup": pickup, "drop": drop}, &job, "Idempotency-Key", fmt.Sprintf("rush-%d-%d", t0.UnixNano(), i))
			out[i] = created{job.ID, time.Since(start), code}
		}()
	}
	wg.Wait()
	wall := time.Since(t0)
	var lat []time.Duration
	codes := map[int]int{}
	var ids []string
	for _, c := range out {
		codes[c.status]++
		if c.status == 201 {
			lat = append(lat, c.latency)
			ids = append(ids, c.id)
		}
	}
	p50, p95, p99 := pct(lat, 50), pct(lat, 95), pct(lat, 99)
	fmt.Printf("  created %d in %.1fs (%.0f orders/s) · latency p50 %v p95 %v p99 %v · statuses %v\n",
		len(ids), wall.Seconds(), float64(len(ids))/wall.Seconds(), p50.Round(time.Millisecond), p95.Round(time.Millisecond), p99.Round(time.Millisecond), codes)
	check("every order accepted", len(ids) == orders, "%d/%d created (statuses %v)", len(ids), orders, codes)
	check("order API stays fast under burst", p95 < 500*time.Millisecond, "p95 %v (target < 500 ms; includes road routing per order)", p95.Round(time.Millisecond))

	// Time to a rider: watch every job until it has one (or is given up).
	assignedIn := map[string]time.Duration{}
	unassigned := 0
	deadline := time.Now().Add(150 * time.Second)
	pendingIDs := append([]string(nil), ids...)
	for len(pendingIDs) > 0 && time.Now().Before(deadline) {
		time.Sleep(3 * time.Second)
		var still []string
		for _, id := range pendingIDs {
			var j struct {
				Status     string
				CreatedAt  time.Time
				AssignedAt *time.Time
			}
			if _, err := do("GET", api+"/v1/jobs/"+id, key, nil, &j); err != nil {
				still = append(still, id)
				continue
			}
			switch {
			case j.AssignedAt != nil:
				assignedIn[id] = j.AssignedAt.Sub(j.CreatedAt)
			case j.Status == "UNASSIGNED":
				unassigned++
			default:
				still = append(still, id)
			}
		}
		pendingIDs = still
	}
	var times []time.Duration
	for _, d := range assignedIn {
		times = append(times, d)
	}
	share := float64(len(assignedIn)) / math.Max(1, float64(len(ids))) * 100
	fmt.Printf("  riders found for %d (%.0f%%), median %v, p95 %v · still searching %d · given up %d\n",
		len(assignedIn), share, pct(times, 50).Round(time.Second), pct(times, 95).Round(time.Second), len(pendingIDs), unassigned)
	check("most orders get a rider within 2.5 min", share >= 90, "%.0f%% assigned (target ≥ 90%% with %d riders for %d orders)", share, riders, orders)
}

// ---- 2. Retry storm ---------------------------------------------------------------------

func retryStorm(key string) {
	body := map[string]any{"pickup": map[string]float64{"lat": 12.9716, "lng": 77.6412}, "drop": map[string]float64{"lat": 12.9352, "lng": 77.6245}}
	idem := fmt.Sprintf("storm-%d", time.Now().UnixNano())
	ids := sync.Map{}
	var created, replayed, other atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var j struct{ ID string }
			code, _ := doStatus("POST", api+"/v1/jobs", key, body, &j, "Idempotency-Key", idem)
			switch code {
			case 201:
				created.Add(1)
			case 200:
				replayed.Add(1)
			default:
				other.Add(1)
			}
			if j.ID != "" {
				ids.Store(j.ID, true)
			}
		}()
	}
	wg.Wait()
	n := 0
	ids.Range(func(any, any) bool { n++; return true })
	check("one job, however many retries", n == 1 && created.Load() == 1, "%d distinct jobs; %d created, %d replayed, %d other", n, created.Load(), replayed.Load(), other.Load())
	moved := map[string]any{"pickup": map[string]float64{"lat": 12.9784, "lng": 77.6408}, "drop": body["drop"]}
	code, _ := doStatus("POST", api+"/v1/jobs", key, moved, nil, "Idempotency-Key", idem)
	check("same key, different order is refused", code == 422, "status %d (want 422)", code)
}

// ---- 3. Two platforms -------------------------------------------------------------------

func twoPlatforms() {
	type platform struct {
		name, key string
		pickups   []map[string]float64
	}
	var ps []platform
	for _, p := range []struct{ name, dir string }{{"BiteRush", "biterush"}, {"OrderNow", "ordernow"}} {
		k, err := readKey(p.dir)
		if err != nil {
			check(p.name+" is running", false, "%v — start it with make dev", err)
			continue
		}
		ps = append(ps, platform{name: p.name, key: k})
	}
	if len(ps) < 2 {
		return
	}
	// Restaurants (BiteRush) and dark stores (OrderNow) in the same part of town.
	ps[0].pickups = []map[string]float64{{"lat": 12.9352, "lng": 77.6245}, {"lat": 12.9116, "lng": 77.6474}}
	ps[1].pickups = []map[string]float64{{"lat": 12.9345, "lng": 77.6229}, {"lat": 12.9128, "lng": 77.6389}}
	drop := map[string]float64{"lat": 12.9105, "lng": 77.638}
	var mu sync.Mutex
	jobsOf := map[string][]string{}
	var wg sync.WaitGroup
	for _, p := range ps {
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var j struct{ ID string }
				pick := p.pickups[i%len(p.pickups)]
				if _, err := do("POST", api+"/v1/jobs", p.key, map[string]any{"pickup": map[string]any{"lat": pick["lat"], "lng": pick["lng"], "name": p.name}, "drop": drop}, &j); err == nil {
					mu.Lock()
					jobsOf[p.name] = append(jobsOf[p.name], j.ID)
					mu.Unlock()
				}
			}()
		}
	}
	wg.Wait()
	time.Sleep(25 * time.Second)
	for _, p := range ps {
		var mine struct{ Agents []struct{ ID string } }
		_, _ = do("GET", api+"/v1/agents", p.key, nil, &mine)
		own := map[string]bool{}
		for _, a := range mine.Agents {
			own[a.ID] = true
		}
		assigned, foreign := 0, 0
		for _, id := range jobsOf[p.name] {
			var j struct{ RiderID string }
			_, _ = do("GET", api+"/v1/jobs/"+id, p.key, nil, &j)
			if j.RiderID != "" {
				assigned++
				if !own[j.RiderID] {
					foreign++
				}
			}
		}
		check(p.name+": orders go to its own riders only", foreign == 0 && assigned > 0, "%d/%d assigned within 25 s, %d to a rider not in %s's fleet", assigned, len(jobsOf[p.name]), foreign, p.name)
	}
}

// ---- 4. Rider vanishes --------------------------------------------------------------------

func riderVanishes(key string) {
	// An order near the sandbox fleet; wait for its rider.
	var j struct{ ID, RiderID, Status string }
	if _, err := do("POST", api+"/v1/jobs", key, map[string]any{"pickup": map[string]float64{"lat": 12.9716, "lng": 77.6412}, "drop": map[string]float64{"lat": 12.95, "lng": 77.63}}, &j); err != nil {
		check("rider replaced after vanishing", false, "create: %v", err)
		return
	}
	first := ""
	waitFor(90*time.Second, func() (int, bool) {
		_, _ = do("GET", api+"/v1/jobs/"+j.ID, key, nil, &j)
		first = j.RiderID
		return 0, j.Status == "ASSIGNED"
	})
	if j.Status != "ASSIGNED" {
		check("rider replaced after vanishing", false, "no rider accepted within 90 s (status %s)", j.Status)
		return
	}
	// The phone dies: block the rider (disconnects them; they can't return).
	_, _ = do("POST", api+"/v1/agents/"+first+"/block", key, map[string]any{"hours": 1}, nil)
	t0 := time.Now()
	waitFor(150*time.Second, func() (int, bool) {
		_, _ = do("GET", api+"/v1/jobs/"+j.ID, key, nil, &j)
		return 0, j.RiderID != "" && j.RiderID != first
	})
	_, _ = do("POST", api+"/v1/agents/"+first+"/unblock", key, map[string]any{}, nil)
	check("rider replaced after vanishing", j.RiderID != "" && j.RiderID != first, "first rider %s went silent; job now with %q after %v (silence threshold 60 s)", first, j.RiderID, time.Since(t0).Round(time.Second))
}

// ---- 5. Cancel races --------------------------------------------------------------------

func cancelRaces(key string) {
	var j struct{ ID string }
	_, _ = do("POST", api+"/v1/jobs", key, map[string]any{"pickup": map[string]float64{"lat": 12.9716, "lng": 77.6412}, "drop": map[string]float64{"lat": 12.95, "lng": 77.63}}, &j)
	code, _ := doStatus("POST", api+"/v1/jobs/"+j.ID+"/cancel", key, map[string]any{}, nil)
	check("cancel right after ordering", code == 200, "status %d", code)
	code, _ = doStatus("POST", api+"/v1/jobs/"+j.ID+"/cancel", key, map[string]any{}, nil)
	check("cancelling twice is refused, not double-processed", code == 409, "status %d (want 409)", code)
	code, _ = doStatus("POST", api+"/v1/jobs/00000000-0000-0000-0000-000000000000/cancel", key, map[string]any{}, nil)
	check("cancelling an unknown order", code == 404, "status %d (want 404)", code)
	outside := map[string]any{"pickup": map[string]float64{"lat": 19.07, "lng": 72.87}, "drop": map[string]float64{"lat": 19.08, "lng": 72.88}}
	code, _ = doStatus("POST", api+"/v1/jobs", key, outside, nil)
	check("order outside the service area", code == 422, "status %d (want 422)", code)
}

// ---- 6. Bursts --------------------------------------------------------------------------

func bursts(key string) {
	stores := []map[string]any{{"lat": 12.9345, "lng": 77.6229, "ref": "a"}, {"lat": 12.9732, "lng": 77.6401, "ref": "b"}, {"lat": 12.9128, "lng": 77.6389, "ref": "c"}}
	lat, codes := burst(200, 50, func() int {
		code, _ := doStatus("POST", api+"/v1/quotes", key, map[string]any{"drop": map[string]float64{"lat": 12.93, "lng": 77.63}, "pickups": stores}, nil)
		return code
	})
	check("200 quotes, 50 at a time", codes[200] == 200 && pct(lat, 95) < time.Second, "p50 %v p95 %v · statuses %v", pct(lat, 50).Round(time.Millisecond), pct(lat, 95).Round(time.Millisecond), codes)

	var j struct{ ID string }
	_, _ = do("POST", api+"/v1/jobs", key, map[string]any{"pickup": map[string]float64{"lat": 12.9716, "lng": 77.6412}, "drop": map[string]float64{"lat": 12.95, "lng": 77.63}}, &j)
	var link struct{ Token string }
	_, _ = do("POST", api+"/v1/jobs/"+j.ID+"/tracking", key, map[string]any{}, &link)
	lat, codes = burst(100, 100, func() int {
		code, _ := doStatus("GET", api+"/v1/tracking/"+link.Token, "", nil, nil)
		return code
	})
	check("100 customers open the same tracking link at once", codes[200] == 100, "p50 %v p95 %v · statuses %v", pct(lat, 50).Round(time.Millisecond), pct(lat, 95).Round(time.Millisecond), codes)
}

func burst(n, conc int, fn func() int) ([]time.Duration, map[int]int) {
	var mu sync.Mutex
	var lat []time.Duration
	codes := map[int]int{}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			t := time.Now()
			c := fn()
			mu.Lock()
			lat = append(lat, time.Since(t))
			codes[c]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	return lat, codes
}

// ---- 7. Invariants ----------------------------------------------------------------------

func invariants(ctx context.Context, dsn string, since time.Time) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		check("database reachable", false, "%v", err)
		return
	}
	defer pool.Close()
	count := func(sql string, args ...any) int {
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			fmt.Println("  query failed:", err)
			return -1
		}
		return n
	}
	n := count(`SELECT count(*) FROM (SELECT rider_id FROM jobs WHERE status IN ('ASSIGNED','AT_PICKUP','PICKED_UP') GROUP BY rider_id HAVING count(*) > 1) x`)
	check("no rider has two active jobs", n == 0, "%d riders with more than one", n)
	n = count(`SELECT count(*) FROM jobs WHERE rider_id LIKE '%/%' AND split_part(rider_id, '/', 1) <> app_id`)
	check("no job was given to another platform's rider", n == 0, "%d cross-platform assignments", n)
	n = count(`SELECT count(*) FROM jobs WHERE status = 'SEARCHING' AND created_at < now() - interval '7 minutes' AND updated_at < now() - interval '6 minutes'`)
	check("no job stuck searching (given up after 5 min)", n == 0, "%d stuck", n)
	n = count(`SELECT count(*) FROM jobs WHERE status IN ('ASSIGNED','AT_PICKUP') AND updated_at < now() - interval '15 minutes'`)
	check("no job stuck with a rider before pickup", n == 0, "%d older than 15 min", n)
	n = count(`SELECT count(*) FROM outbox WHERE published_at IS NULL AND created_at < now() - interval '30 seconds'`)
	check("every event reached Kafka (outbox drained)", n == 0, "%d unpublished for 30 s+", n)
	n = count(`SELECT count(*) FROM jobs j WHERE created_at >= $1 AND NOT EXISTS (SELECT 1 FROM job_history h WHERE h.job_id = j.id)`, since)
	check("every job has a timeline", n == 0, "%d jobs without history", n)
}

// ---- helpers ------------------------------------------------------------------------------

func do(method, url, key string, body, out any) (int, error) {
	return doStatus(method, url, key, body, out)
}

func doStatus(method, url, key string, body, out any, headers ...string) (int, error) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	if res.StatusCode >= 400 {
		return res.StatusCode, fmt.Errorf("%s %s: %d", method, url, res.StatusCode)
	}
	return res.StatusCode, nil
}

func waitFor(max time.Duration, poll func() (int, bool)) int {
	deadline := time.Now().Add(max)
	for {
		n, ok := poll()
		if ok || time.Now().After(deadline) {
			return n
		}
		time.Sleep(time.Second)
	}
}

func pct(ds []time.Duration, p float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[int(math.Min(float64(len(s)-1), math.Ceil(p/100*float64(len(s)))-1))]
}

// point: somewhere in the busy core of Bengaluru (where the simulator rides).
func point(rng *rand.Rand) map[string]float64 {
	return map[string]float64{"lat": 12.88 + rng.Float64()*0.18, "lng": 77.53 + rng.Float64()*0.19}
}

// near: a drop 1.5–6 km from p (food-delivery distances).
func near(rng *rand.Rand, p map[string]float64) map[string]float64 {
	d := 1500 + rng.Float64()*4500
	a := rng.Float64() * 2 * math.Pi
	return map[string]float64{"lat": p["lat"] + d*math.Cos(a)/111320, "lng": p["lng"] + d*math.Sin(a)/(111320*math.Cos(p["lat"]*math.Pi/180))}
}

func readKey(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join("examples", dir, ".data", "keys.json"))
	if err != nil {
		return "", err
	}
	var k struct{ SecretKey string }
	if err := json.Unmarshal(b, &k); err != nil || !strings.HasPrefix(k.SecretKey, "sk_") {
		return "", fmt.Errorf("no key in examples/%s/.data/keys.json", dir)
	}
	return k.SecretKey, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "scenarios:", err)
	os.Exit(1)
}
