# Phase 3 results — failover and fencing

Run on 2026-12-03 with `make dev`: 3 dispatch instances (12 job-events
partitions, 4 each), 200 simulated riders, 15 jobs per minute.
Same single laptop as Phase 1 (Apple M2, 8 GB).

## T1 — kill an instance (SIGKILL, no clean shutdown)

| Run | Killed | Partitions reassigned | Recovery | Notes |
|---|---|---|---|---|
| 1 | dispatch-2 at 23:07:07.0 | 23:07:17.1 | **10.1 s** | Restarted process rejoined first and got the partitions (epoch 1 → 2); it loaded **1 open job the dead process had left** from PostgreSQL. |
| 2 (from the console) | dispatch-1 at 23:12:50 | 23:13:00 | **~10 s** | Survivors took its zones: dispatch-2 → [4 8], dispatch-3 → [0 9]; zones changed colour on the map; one open job carried over. |

Recovery time = Kafka's session timeout (set to 10 s): that is how long
the group waits before declaring a silent member dead. Lower is faster
failover but more false alarms on a slow network.

## T2 — pause an instance past the session timeout, then resume

| Time | Event |
|---|---|
| 23:08:45 | dispatch-3 frozen with SIGSTOP while owning partitions [0 4 8 9] |
| 23:08:54.9 | Kafka reassigns them: dispatch-2 takes [0 9], dispatch-1 takes [4 8] — epochs 1 → 2 |
| 23:08:58 | dispatch-3 resumed; Kafka immediately tells it the partitions are **lost**; it drops them without writing |
| 23:08:59.9 | It rejoins as a new member; cooperative rebalance gives it [8 9 10 11] with **new epochs** and it reloads their open job and open offer |

**On fencing:** in this live run the paused instance held no in-flight
offer when it woke, so it had nothing stale to write (0 fenced writes) —
Kafka's "lost" signal arrived first. Fencing matters when a zombie wakes up
*with work in hand* (an offer timer firing, a retry tick). That case is
reproduced deterministically in `TestEngine/zombie...`: the stale expiry is
refused with `ErrFenced`, the zombie drops the partition, and the new owner
continues. The console shows such refusals as `FENCED` events.

## Correctness after all failure runs

Checked in PostgreSQL after 3 kills/pauses and 108 jobs:

| Check | Result |
|---|---|
| Riders with more than one active job | **0** |
| Open jobs waiting more than 60 s for a rider | **0** |
| Jobs no owner ever picked up | **0** |
| Partition epochs | 2 – 6 per partition (each change of owner fenced the previous one) |

The single `UNASSIGNED` job in the database is the first Phase 2 smoke-test
job, created before any dispatch instance existed; on first start it was
already past the 5-minute give-up window.

## Incidents found while running Phase 3 (unplanned, and what changed)

**1. Valhalla OOM-killed.** A 40 × 15 travel-time matrix on 4 worker
threads pushed Valhalla past its 512 MB container limit. Dispatch kept
assigning jobs on straight-line estimates (6 "degraded" rankings across
the instances) until it was back. → Valhalla now has 1 GB; all
infrastructure containers got `restart: unless-stopped`.

**2. All infrastructure restarted under live traffic.** Applying the
restart policy recreated PostgreSQL, Valkey and Kafka while every service
was running. All 8 service processes survived without restarting;
362 of 96,060 GPS pings (0.4 %) were dropped while Kafka was down (by
design — a ping is stale in seconds); Valkey lost all rider state, yet
**no rider got two active jobs** (the database constraint held).

**3. Location service silently stuck.** ~5 minutes later Kafka's group
coordinator failed internally (`Histogram recorded value cannot be
negative`) and kept the `location` group rebalancing. Root cause (found the
next day, when the group still could not settle and shutdowns took ~30 s):
**a known Kafka 4.1.0 bug, KAFKA-19888** — after a backwards clock jump
(Docker Desktop's VM clock) the coordinator throws on a negative duration in
a metrics histogram and does not recover until restart; it then fails to
store group assignments ("COORDINATOR_NOT_AVAILABLE when storing group
assignment", every 5 s). **Fixed by upgrading to Kafka 4.1.2**, whose
release notes list KAFKA-19888: the group is Stable again and a member that
joins and leaves now exits in 0.1 s instead of ~30 s. The process stayed up
and its health check said *healthy* while it processed nothing; online
riders fell to 0. Restarting Kafka and the service recovered it
(200 riders back, backlog drained). Changes:
- location's consumer session timeout 45 s → **10 s** (a dead member no
  longer blocks the group for 45 s);
- the console's health check for the location service now fails when the
  **backlog** grows (> 3,000 events), not only when the process is down —
  "running" is not the same as "working".
