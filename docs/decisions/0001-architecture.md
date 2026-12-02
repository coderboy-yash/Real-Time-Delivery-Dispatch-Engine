# 0001 — Overall architecture

Status: accepted · Phase 0

## Problem

Assign each delivery order to the best available rider, in real time, for a
whole city. Thousands of riders send GPS every few seconds. Orders arrive
continuously. The system must:

1. know where every rider is right now,
2. choose riders by real road travel time, not straight-line distance,
3. never assign one rider to two orders,
4. never lose an order — even when a server, the database, the message broker
   or the routing engine fails.

Points 1–2 are the obvious part. Points 3–4 are the hard part and the focus of
this project.

## Decision

Split the work into small services connected by Kafka, and split the **city**
into regions so that each region is handled by exactly one dispatch instance
at a time.

```mermaid
flowchart LR
  R[Rider apps<br/>simulated] -- gRPC stream --> G[gateway]
  C[Customers<br/>simulated] -- REST --> O[order]
  G -- rider-locations<br/>keyed by region --> K[(Kafka)]
  K --> L[location]
  L --> V[(Valkey<br/>live positions)]
  O --> P[(PostgreSQL<br/>orders + outbox)]
  P -- outbox --> K
  K -- order-events<br/>keyed by region --> D[dispatch × N]
  D --> V
  D --> H[Valhalla<br/>road ETAs]
  D --> P
  K --> T[tracking]
  T -- WebSocket --> C
```

| Part | Job | Why it exists |
|---|---|---|
| gateway | Entry point for riders | Keeps the long-lived rider connections separate from the logic |
| location | Keeps live rider positions | High write rate; needs to be fast and independent |
| order | Owns orders and their states | One owner for order data; transactional outbox lives here |
| dispatch | Matches orders to riders | The core; runs as several instances, each owning some regions |
| tracking | Live rider position to customers | Fan-out to many WebSocket clients |
| simulator | Fake riders and customers | Load generator and demo |
| demo-api + web | Demo UI | Makes the backend's behaviour visible |

| Component | Why this one |
|---|---|
| Kafka | Partitions keyed by region give "one owner per region"; consumer-group rebalancing gives failover |
| PostgreSQL | Transactions — needed for the outbox and for safe conditional assignment |
| Valkey | In-memory speed for thousands of location writes per second; geo search built in |
| Valhalla | Open-source routing engine with a fast many-to-many travel-time matrix |
| H3 | Splits the city into equal hexagons, a clean unit for regions |

## Key ideas (each gets its own decision note when built)

- **One owner per region** — no two dispatch instances ever compete for the
  same riders, so they don't need to lock each other.
- **Region epochs (fencing)** — an instance that was paused and lost its
  regions cannot write stale assignments after it wakes up.
- **Transactional outbox** — an order and its event are saved in one database
  transaction, so an event is never lost and never sent for an unsaved order.
- **Idempotent consumers** — Kafka may deliver a message twice; every
  consumer is safe to run twice.
- **Rider leases** — a rider held for an offer is released automatically if
  the holder crashes.
- **Batched optimal matching** — collect orders for ~2 seconds per region and
  solve the best overall assignment (Hungarian algorithm) instead of
  nearest-first.

## Alternatives considered

- **One big service.** Simpler, but can't show failover, partitioning or
  fencing — and a single crash stops everything.
- **Distributed locks on every rider instead of region ownership.** Works, but
  every assignment needs a network round-trip for the lock, and a lock alone
  does not stop a paused process from writing after its lock expired.
- **NATS JetStream instead of Kafka.** Lighter, but Kafka's partition +
  consumer-group model is exactly the ownership model we want.

## Constraints

- Only open-source software and public OpenStreetMap data.
- Runs locally on an 8 GB laptop with Docker Compose; every container has a
  memory limit.
