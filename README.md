# Real-Time Delivery Dispatch Engine

**Real-time rider dispatch as an API**, in Go: the system that decides
**which rider gets each order** — the problem behind every order on
platforms like Swiggy, Zomato, Zepto, Uber and Rapido. Built as a
multi-tenant engine that any such platform could plug its rider app and
backend into ([product overview](docs/product.md)).

It tracks thousands of riders streaming GPS, matches orders to riders by real
road travel time, and is built to keep working when parts of it fail: no lost
orders and no rider assigned twice, even when servers crash.

> **Status:** Phase 2 — the full assignment flow works end to end: create a
> job (pickup → drop), the engine offers it to the fastest rider by road
> time, the rider accepts or declines, drives to the pickup and on to the
> drop. Next: Phase 3, the city split across several dispatch instances
> with failover.

## Run it locally

Requirements: Docker (with Compose), Go 1.26+, Node.js 22+,
[`osmium-tool`](https://osmcode.org/osmium-tool/),
[`pmtiles`](https://docs.protomaps.com/pmtiles/cli).

```sh
make tiles            # OpenStreetMap data for Bengaluru -> Valhalla routing tiles
make basemap          # background map, fonts and icons for the UI (offline)
make up               # PostgreSQL, Valkey, Kafka, Valhalla — waits until healthy
make web-install      # UI dependencies
make dev              # gateway, location, simulator, demo API, UI -> http://localhost:5173
```

In the console (Live operations):

1. Pick a fleet size in **Sandbox fleet** (100 – 1,000 riders).
2. Click **+ New job**, click the map for the **pickup**, click again for the
   **drop**, press **Dispatch** — and watch a rider get offered the job,
   accept, drive to the pickup and on to the drop, with a step-by-step
   timeline.
3. Or turn on **Auto-create jobs** (5 – 30 per minute) to see the whole city
   working.

Other useful commands: `make check-valhalla` (a real route and travel-time
matrix in Bengaluru), `make test` (all tests, including end-to-end tests that
start Kafka and Valkey in Docker), `make measure` (throughput at 200 / 600 / 1,000
riders).

`make help` lists every command.

## Architecture

See [docs/decisions/0001-architecture.md](docs/decisions/0001-architecture.md).
Every major design choice has a short note in [docs/decisions/](docs/decisions/).

### Phase 2: assigning jobs

```
platform backend --POST /v1/jobs--> jobs service --outbox--> Kafka job-events --> dispatch
dispatch: nearby available riders -> road ETA (Valhalla matrix) -> lease + offer --Valkey inbox--> gateway --> rider app
rider app --accept / decline / trip progress--> gateway --> Kafka rider-events --> dispatch --> PostgreSQL
```

- A rider can never get two active jobs: a **partial unique index** in
  PostgreSQL refuses it, even if the code had a bug.
- Every status change is a **conditional update** (`WHERE status = expected`),
  so concurrent actors can't overwrite each other; tested with 10 dispatchers
  racing for one job.
- **Transactional outbox** (a job and its event are saved together),
  **idempotent consumers** (event IDs recorded in the same transaction),
  **Idempotency-Key** on the API, offers that **expire** and move on.
- Details: [0006](docs/decisions/0006-job-assignment.md).

### Phase 1: rider locations

```
simulated riders --gRPC stream--> gateway --Kafka (key = rider)--> location --> Valkey (per-region geo index)
```

- One long-lived gRPC stream per rider; per-stream rate limit; updates
  outside the city or with bad timestamps are dropped.
- Topic keyed by **rider**, so one rider's updates stay in order even when
  they cross regions ([0004](docs/decisions/0004-regions-and-location-topic.md)).
- The location service is safe under duplicates, reordering and crashes:
  newest-device-time wins, atomic region moves in one Lua script, offsets
  committed only after Valkey has the data, offline sweep after 30 s of
  silence ([0005](docs/decisions/0005-location-pipeline.md)).

## Stack

Go · Apache Kafka (KRaft) · PostgreSQL · Valkey · Valhalla · OpenStreetMap ·
gRPC / Protocol Buffers · React + TypeScript + MapLibre. Everything is open
source and runs locally with Docker Compose.

## Data

Map data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright),
available under the Open Database License (ODbL). Background map tiles from
[Protomaps](https://protomaps.com).
