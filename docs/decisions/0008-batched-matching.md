# 0008 — Batched optimal matching (Hungarian algorithm)

Status: accepted · Phase 3

## Problem

Greedy matching — each job, as it arrives, takes its fastest free rider —
is locally right and globally wrong. Example:

|  | pickup A | pickup B |
|---|---|---|
| rider R1 | 1 min | 1.7 min |
| rider R2 | 2 min | 15 min |

A arrives first and takes R1; B is left with a 15-minute rider: 16 min in
total. Giving A to R2 and B to R1 costs 3.7 min.

## Decision

Each dispatch instance collects the jobs waiting in its zones for a short
**batch window (2 s)**, then solves them together:

1. candidates per job (nearby available riders, as before);
2. **one** Valhalla matrix call: every candidate rider → every pickup
   (split automatically above Valhalla's 2,500-pair limit);
3. cost[job][rider] = road time, or *forbidden* if the rider isn't a
   candidate for that job;
4. **Hungarian algorithm** (`internal/matching`, written from scratch):
   the assignment with the lowest total pickup time, each rider used at
   most once; jobs that can't be matched wait for the next batch;
5. offers go out through the same fenced, leased path as before.

Declined or expired jobs rejoin the next batch.

## Trade-offs

| | Greedy | Batched optimal |
|---|---|---|
| First offer | immediately | after ≤ 2 s |
| Quality at peak (scarce riders) | baseline | 11% lower pickup time in a hotspot; 8% more jobs served city-wide (measured) |
| Quality off-peak | ≈ optimal | ≈ greedy (≤ 4% better) |
| Compute | one matrix per job | one matrix per batch; solver O(n³), 0.26 ms for 100 × 300 |

The window is a tuning knob: longer windows find better global matches
but delay every job's first offer. 2 s is short next to a rider's 15 s to
answer and a typical 3–10 min pickup.

`MATCHING=greedy` keeps the Phase 2 behaviour (used for comparison).

## Why Hungarian and not something fancier

The problem as posed — one job per rider, minimise total travel time — is
exactly the *assignment problem*, which the Hungarian algorithm solves
**optimally** in polynomial time. Batches here are tens of jobs, so O(n³)
is far below a millisecond. Real platforms add more terms to the cost
(rider rating, fairness, food-ready time, batching two orders on one
trip); those change the cost matrix, not the solver.

Tested against brute force on 500 random problems (rectangular, with
forbidden pairs) — same number of jobs matched and same minimum total
every time, and never worse than greedy.
