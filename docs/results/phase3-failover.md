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
