# 0004 — City regions and the rider-locations topic

Status: accepted · Phase 1

## Regions: H3 resolution 6

The city is divided into hexagons using [H3](https://h3geo.org) at
**resolution 6**: each cell is about **36 km²** (edge ≈ 3.7 km). The project
area (Greater Bengaluru, ~2,100 km²) becomes **~60 regions**.

Why hexagons: every neighbour of a hexagon is the same distance away (a
square grid has near and far diagonal neighbours), so "this region plus the
ring around it" is a fair search area in every direction.

Why resolution 6:

| Resolution | Cell area | Regions in Bengaluru | Problem |
|---|---|---|---|
| 5 | ~250 km² | ~9 | Too few to spread over several dispatch instances |
| **6** | **~36 km²** | **~60** | A 3–4 km rider search touches a region + its neighbours |
| 7 | ~5 km² | ~420 | A rider search touches dozens of regions |

A region's ID is the H3 cell index as a hex string, e.g. `8661892a7ffffff`.

## Topic `rider-locations`: keyed by rider, not by region

Kafka only keeps messages **in order within one partition**. The message key
decides the partition.

If the key were the **region**, a rider driving from region A into region B
would have their updates in two partitions, read by two consumers in
parallel. An older update from A could be processed *after* a newer one
from B, putting the rider back in A — or in both.

With the key = **rider_id**, all of one rider's updates go to one partition,
are read by one consumer, in order. The location service can move a rider
between regions safely.

Region keying is still the plan for **order events** (Phase 2): dispatch
owns regions, so it needs all of one region's orders on one partition.

> Rule: choose the key by what the **consumer** needs to see in order.

Even with rider keys, the location service never trusts arrival order alone:
Kafka redelivers messages after a crash or rebalance, so each update carries
the device's `recorded_at` time and older updates are ignored (see 0005).

## Topic settings

| Setting | Value | Why |
|---|---|---|
| Partitions | 12 | Room for up to 12 parallel consumers; divides evenly by 2, 3, 4, 6 |
| Retention | 1 hour | A location is useless after a few seconds; only kept for replay/debugging |
| Producer | idempotent, acks=all | No duplicates from producer retries; a write counts only when stored |
| Compression | lz4 | GPS messages are small and repetitive; cheap CPU |

## Rate limiting rider updates

Each rider has one long-lived stream to **one** gateway instance, so a
per-stream limiter in memory (`golang.org/x/time/rate`) is exact — no network
call needed. A shared limiter in Valkey is only needed when one client's
requests can land on *different* instances: that is the order API in Phase 2,
where it will be built.
