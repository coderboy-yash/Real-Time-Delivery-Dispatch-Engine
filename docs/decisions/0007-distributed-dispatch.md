# 0007 — Several dispatch instances: ownership, failover, fencing

Status: accepted · Phase 3

## Goal

Run N dispatch instances. Each job is handled by exactly one of them; if an
instance crashes, its jobs move to the others within seconds; and an
instance that was *paused* (long GC pause, frozen VM, network partition)
and wakes up after losing its jobs can never make a stale assignment.

## Ownership = Kafka partitions of `job-events`

`job-events` is keyed by the pickup's zone, so each zone always lands in the
same partition (12 partitions). The dispatch instances form one consumer
group (`dispatch`); Kafka gives each instance a set of partitions, which
means a set of zones. **Owning a partition = being the only instance that
matches, offers and times out the jobs in it.**

- Every job row stores its `partition` (computed at creation with the same
  hash Kafka's producer uses), so an instance that gains a partition can
  load exactly those jobs from PostgreSQL.
- **Crash →** the instance stops heartbeating; after the session timeout
  (10 s) Kafka reassigns its partitions; the new owners reload SEARCHING /
  OFFERED jobs and re-arm offer timers. Nothing is lost: the jobs are in
  PostgreSQL, not in the dead process's memory.
- **Cooperative-sticky** rebalancing: when an instance joins or leaves, only
  the partitions that must move are moved; the rest keep working.

## Rider answers don't follow zones

`rider-events` is keyed by **rider** (one rider's answers and trip progress
stay in order) — but a rider's partition says nothing about which dispatch
instance owns the job. So rider events are handled by a separate,
**stateless** consumer group (`dispatch-riders`) that any instance runs:

1. Apply the change in PostgreSQL (conditional updates + `processed_events`,
   exactly as before — safe no matter which instance does it).
2. Update the rider's state and tell the rider (accepted / expired).
3. Write an `OfferAnswered` event to the **outbox → `job-events`**, keyed by
   the job's zone, so the zone's owner learns about it and, on a decline,
   offers the job to the next rider.

## Fencing: region epochs

The danger: instance A is paused for 30 s. Kafka gives A's partitions to B.
A wakes up — its timers fire, it still believes it owns those jobs, and it
offers a job that B has already offered. Locks with expiry don't solve this:
A doesn't know its lock expired while it was frozen.

The fix is a **fencing token**:

```sql
partition_epochs (partition int PRIMARY KEY, epoch bigint, owner text)
```

- When an instance is **assigned** a partition it runs
  `UPDATE partition_epochs SET epoch = epoch + 1, owner = me RETURNING epoch`
  and remembers that number.
- Every **owner-only write** (open an offer, expire an offer, give up on a
  job) re-checks, inside the same transaction:
  `SELECT epoch FROM partition_epochs WHERE partition = $p FOR SHARE` must
  equal the remembered epoch — otherwise the write is refused (`ErrFenced`).
- `FOR SHARE` makes the check race-free: B's epoch bump waits for any write
  A has in flight to commit first, and any write A starts afterwards sees
  the new epoch and is refused.

A zombie A therefore can't change anything; it logs the refused write,
drops the job, and rejoins the group as a normal member.

Writes from the stateless rider-event processor are not fenced: they don't
depend on ownership, and conditional updates already make them safe.

## Failure demo (Phase 3 console)

| Action | What happens |
|---|---|
| **Kill** an instance (SIGKILL) | After ~10 s its partitions move; zones change colour; open jobs continue; it restarts and rejoins. |
| **Pause** an instance (SIGSTOP) past 10 s, then **resume** | Its partitions move with new epochs; on resume its stale writes are refused — visible in the event feed and the `dispatch_fenced_writes_total` metric. |

## Alternatives considered

- **Shard by rider instead of by zone** — a job's candidates come from
  several riders' shards; every match would need cross-instance locking.
- **A single leader dispatcher with a standby** — simple, but one instance
  does all the work, and the failover question (two leaders after a pause)
  needs fencing anyway.
- **Valkey lock per zone with TTL** — the classic "Redlock" problem: a
  paused holder doesn't know its lock expired. A fencing token checked by
  the database (where the writes happen) is the standard fix.
