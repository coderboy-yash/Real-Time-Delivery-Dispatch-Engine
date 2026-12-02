# Phase 1 results — location pipeline

Measured with `make measure` (scripts/measure-locations.sh) on 2026-12-03.

**Machine:** Apple M2, 8 GB RAM, 8 cores. Docker, Kafka, Valkey, Valhalla,
every service *and* the simulator all run on this one laptop — these are
numbers for that setup, not a cluster.

Each row: the fleet is brought up and allowed to settle, then measured for
60 seconds. Riders send GPS every 2–5 s (≈ 1 update per rider every 3 s).

| Riders | Accepted by gateway /s | Stored by location service /s | Max consumer lag | Avg batch (decode → coalesce → Valkey → commit) | gateway CPU · RAM | location CPU · RAM | Kafka CPU · RAM | Valkey CPU · RAM |
|---|---|---|---|---|---|---|---|---|
| 200 | 65 | 65 | 2 | 9.1 ms | 3% · 38 MB | 4% · 24 MB | 12% · 598 MiB | 2% · 11 MiB |
| 600 | 197 | 197 | 8 | 8.9 ms | 4% · 54 MB | 5% · 61 MB | 15% · 598 MiB | 3% · 11 MiB |
| 1,000 | 335 | 335 | 21 | 8.9 ms | 9% · 60 MB | 8% · 26 MB | 18% · 599 MiB | 3% · 11 MiB |

## Reading it

- **Nothing is dropped or left behind:** every update the gateway accepted
  was stored, at every fleet size.
- **Real time:** the worst backlog seen was 21 events — a fraction of a
  second of traffic.
- **Throughput grows linearly with the fleet** (≈ riders ÷ 3 per second),
  and batch time stays flat at ~9 ms: the pipeline is far from its limit.
- **Light on resources:** each Go service uses under 10% of one core and
  under 65 MB of RAM at 1,000 riders. Kafka's ~600 MiB is mostly its fixed
  JVM heap.

## Why 1,000 riders is the cap here

The simulator runs on the same laptop as everything it measures. Larger
fleets mostly measure the simulator competing for CPU, not the pipeline.
An earlier run reached ~1,650 updates/s at 5,000 riders before the fleet
was capped.
