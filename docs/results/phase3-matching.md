# Phase 3 results — greedy vs optimal (Hungarian) matching

Measured with `go run ./cmd/matchbench` on 2026-12-03, real road travel
times from Valhalla (motorcycle), same laptop as the other results.

**Method.** Each trial places riders and a batch of 15 jobs at random
(seeded — the same seed gives the same scenarios), gets every
rider → pickup travel time from Valhalla in one matrix call, and assigns
the batch two ways **on identical inputs**:

- **greedy** — jobs in arrival order, each takes its fastest free rider
  (what dispatch did in Phase 2)
- **optimal** — the assignment with the lowest total pickup time
  (Hungarian algorithm, `internal/matching`)

A rider more than 5 km (straight line) from a pickup is not a candidate,
as in dispatch. 30 trials × 15 jobs = 450 jobs per row. Two areas:
**city-wide** (Greater Bengaluru core, jobs rarely compete) and **hotspot**
(~3.5 × 3.5 km around Koramangala, a lunch rush — jobs compete for the
same riders).

## Scarce riders — 18 riders for 15 jobs (peak hour)

| Area | Strategy | Avg pickup ETA | 90th pct | Worst | Jobs that got a rider |
|---|---|---|---|---|---|
| city-wide | greedy | 7.4 min | 11.3 min | 28.3 min | 297 / 450 |
| city-wide | optimal | 7.3 min | 10.9 min | 27.9 min | **321 / 450 (+8.1%)** |
| hotspot | greedy | 3.3 min | 5.6 min | 12.1 min | 450 / 450 |
| hotspot | optimal | **2.9 min (−11.0%)** | 5.4 min | **10.4 min** | 450 / 450 |

## Plenty of riders — 40 riders for 15 jobs

| Area | Strategy | Avg pickup ETA | 90th pct | Worst | Jobs that got a rider |
|---|---|---|---|---|---|
| city-wide | greedy | 6.3 min | 10.4 min | 30.0 min | 420 / 450 |
| city-wide | optimal | 6.3 min | 10.4 min | 30.2 min | 432 / 450 (+2.9%) |
| hotspot | greedy | 1.8 min | 3.2 min | 7.3 min | 449 / 450 |
| hotspot | optimal | 1.8 min (−4.1%) | 3.1 min | 7.3 min | 449 / 450 |

## Reading it

- **Batching pays off when riders are scarce and jobs compete** — exactly
  peak hour, when dispatch quality matters most: **11% lower average
  pickup time** in a hotspot, and **8% more jobs served** city-wide (greedy
  strands jobs whose only nearby rider was taken by an earlier job that had
  other options).
- **With plenty of riders, greedy is already close to optimal** (≤ 4%):
  jobs rarely want the same rider. The cost of batching — waiting up to the
  2 s window before the first offer — is then not worth much; that is a
  tuning decision, not a free win.
- City-wide averages compare slightly different sets of jobs (optimal
  serves more of them, including some far ones), so "jobs served" is the
  meaningful city-wide number.

## Cost

The Hungarian solver itself is negligible: 100 jobs × 300 riders in
**0.26 ms** (`go test -bench . ./internal/matching`). The travel-time
matrix from Valhalla dominates.

Found while running this: a 40 × 15 matrix on 4 worker threads pushed
Valhalla past its 512 MB container limit and it was OOM-killed; dispatch
kept working on straight-line estimates (degraded mode) until it was back.
Valhalla now has 1 GB and a restart policy.
