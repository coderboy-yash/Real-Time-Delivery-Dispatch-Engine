# 0006 — Job assignment: how a rider gets a job

Status: accepted · Phase 2

## The flow (same shape as food-delivery and ride-hailing apps)

```
 platform backend          jobs service         dispatch                gateway          rider app
 POST /v1/jobs ──────────► job SEARCHING ──Kafka job-events──►
                                                find nearby AVAILABLE riders
                                                rank by road ETA (Valhalla matrix)
                                                lease best rider, create offer
                                                job OFFERED ──── Valkey inbox ───► Offer (15 s)
                                                                              ◄── accept / reject
                                                ◄──── Kafka rider-events ──────────
                                 accept: job ASSIGNED, rider ON_JOB  ──► OfferResult ASSIGNED
                                 reject / no answer: next rider, job SEARCHING again
                                                                       rider drives to pickup
                                                ◄── ARRIVED_AT_PICKUP, PICKED_UP, DELIVERED ──
                                 job DELIVERED, rider AVAILABLE again
```

Job states:

```
SEARCHING ─► OFFERED ─► ASSIGNED ─► AT_PICKUP ─► PICKED_UP ─► DELIVERED
    ▲           │           │            │
    └───────────┘ declined / expired     │
SEARCHING, OFFERED, ASSIGNED, AT_PICKUP ─► CANCELLED
SEARCHING ─► UNASSIGNED   (no rider found within 5 minutes)
```

## Choosing a rider

1. Look for riders near the pickup in the pickup's zone **and the six zones
   around it** (a pickup near a zone edge has its closest riders next door).
   Radius widens 3 km → 5 km → 8 km if nobody is found.
2. Keep only riders who are **available** (not offered or on a job), have not
   already declined this job, and were heard from recently.
3. Take the 8 nearest by straight line, then ask Valhalla for their **real
   road travel time** to the pickup in one matrix call, and pick the fastest.
   (Straight-line nearest is often wrong: rivers, flyovers, one-way roads.)

Phase 3 replaces "one job at a time" with batched optimal matching.

## Guarantees and how each is enforced

| Guarantee | Enforcement |
|---|---|
| A rider never has two active jobs | **Partial unique index** in PostgreSQL: `UNIQUE (rider_id) WHERE status IN (ASSIGNED, AT_PICKUP, PICKED_UP)`. The database refuses a double assignment even if the code had a bug. |
| A rider never holds two open offers | Partial unique index on offers: `UNIQUE (rider_id) WHERE status = 'PENDING'`, plus a Valkey **lease** (`SET NX` with expiry) taken before offering. |
| A job never has two open offers | Partial unique index: `UNIQUE (job_id) WHERE status = 'PENDING'`. |
| State only moves along allowed arrows | Every write is a **conditional update**: `UPDATE ... WHERE id = $1 AND status = $expected`. If someone else changed it first, zero rows change and we know. |
| A late "accept" after the offer expired does nothing | Accept only succeeds `WHERE status = 'PENDING' AND expires_at > now()`; the rider is told the offer expired. |
| A crashed dispatcher doesn't lose jobs | Jobs and offers live in PostgreSQL. On start, dispatch reloads every SEARCHING / OFFERED job and re-arms offer timers. Leases expire on their own. |
| A job is never lost between "saved" and "announced" | **Transactional outbox**: the job row and its `JobCreated` event are written in one transaction; a publisher sends outbox rows to Kafka afterwards. |
| Duplicate events are harmless | Consumers record each `event_id` in `processed_events` **in the same transaction** as the change it causes; a repeat is skipped. |
| Retried API calls don't create duplicate jobs | `Idempotency-Key` header, unique in the table; a retry returns the original job. |

## Getting offers to the rider's phone

Dispatch publishes the offer to a Valkey channel for that rider
(`inbox:<rider>`); every gateway listens, and the one holding that rider's
stream forwards it. Pub/sub is fire-and-forget — if the message is lost, the
offer simply **expires** after 15 s and goes to the next rider. Offers are
time-bound by nature, so that is the right trade-off (no extra durable queue).

Answers and trip progress travel the other way through Kafka
(`rider-events`, keyed by rider, so one rider's events stay in order).

## Alternatives considered

- **Nearest rider by straight line** — simple, often wrong in a real city.
- **Lock the rider in Valkey only** — a lock can expire while a slow
  process still believes it holds it; the database constraint is the final
  word, the lease just avoids pointless attempts.
- **Durable offer queue per rider** — more moving parts for messages that
  are useless after 15 seconds.
