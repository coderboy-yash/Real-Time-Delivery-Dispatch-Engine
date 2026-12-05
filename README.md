# Real-Time Delivery Dispatch Engine

**Real-time rider dispatch as an API**, in Go: the system that decides
**which rider gets each order** — the problem behind every order on
platforms like Swiggy, Zomato, Zepto, Uber and Rapido. Built as a
multi-tenant engine that any such platform could plug its rider app and
backend into ([product overview](docs/product.md)).

It tracks thousands of riders streaming GPS, matches orders to riders by real
road travel time, and is built to keep working when parts of it fail: no lost
orders and no rider assigned twice, even when servers crash.

> **Status:** Phase 3 complete — three dispatch instances share the city
> with failover (~10 s) and fencing; jobs are matched in 2 s batches with
> the Hungarian algorithm (11 % lower pickup time at a lunch-rush hotspot,
> 8 % more jobs served city-wide vs greedy, measured).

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

Then:

- **BiteRush** (food, http://localhost:5175) and **OrderNow** (quick commerce,
  http://localhost:5176) are two independent platforms on the one engine.
  Order something and follow the rider on the tracking map; their admins
  hold their restaurants, stores, menus and riders.
- **Dispatch console** (http://localhost:5173) is the engine's side:
  - **Platform**: health of Kafka, Valkey, PostgreSQL, Valhalla and the
    services; throughput; the dispatch cluster. Press **Kill** on a dispatch
    instance and within ~10 s the others take over its zones; **Pause** one
    past 10 s and **Resume** it to see its stale writes refused (fencing).
  - **Clients**: pick BiteRush or OrderNow to see what the engine holds for
    it: API keys, riders online and their state, jobs with their timelines.
  - **Docs**: integration guide and API reference.

`make scenarios` runs real-life checks against the running stack: retry
storms, a rider vanishing mid-job, cancel races, quote and tracking bursts,
two platforms at once, a 300-order rush, and database invariants.

Other useful commands: `make check-valhalla` (a real route and travel-time
matrix in Bengaluru), `make test` (all tests, including end-to-end tests that
start Kafka and Valkey in Docker), `make measure` (throughput at 200 / 600 / 1,000
riders).

`make help` lists every command.

## Architecture

See [docs/decisions/0001-architecture.md](docs/decisions/0001-architecture.md).
Every major design choice has a short note in [docs/decisions/](docs/decisions/).

### Platform: an engine, not a system of record

- **Stores no master data.** Platforms keep their restaurants, customers and
  drivers. A job carries its pickup and drop (`{lat, lng, name, ref}`); a
  driver's ID, name and vehicle travel inside a signed, expiring login token
  (HMAC-SHA256) the platform requests per shift. Finished jobs are purged
  after 7 days. ([0010](docs/decisions/0010-engine-stores-no-master-data.md))
- **Isolation by construction:** drivers are `<app>/<driverId>` inside the
  engine and live positions are indexed per app (`geo:<app>:<region>`), so
  dispatch only ever looks at the job's own app's drivers. Tested with another
  app's driver 30 m from the pickup. ([0009](docs/decisions/0009-agents-and-tenant-isolation.md))
- **Instant blocking** without a directory: an expiring Valkey deny-list entry
  plus a pub/sub kick closes the driver's stream within a second.
- **Live tracking is the engine's:** a per-job tracking token and an embeddable
  `<dispatch-tracking>` widget (hosted page: map, the partner's vehicle
  gliding along the road, road ETA). The platform's site has no map code.
- **BiteRush demo** ([examples/biterush](examples/biterush/)): a fictional
  food-delivery platform integrated with three API calls. Its **Admin** adds
  restaurants, menus and delivery partners and runs shifts; its **Customer UI**
  takes orders. Drivers on shift are simulated with exactly the tokens
  BiteRush issued; the customer watches the partner's vehicle move along the
  road to their door in the embedded tracking widget.
- **Dark stores** (quick commerce): `POST /v1/quotes` answers "from each of
  these pickups, how soon could my riders deliver here right now?" (live rider
  positions + two Valhalla matrix calls, nothing stored).
  **OrderNow** ([examples/ordernow](examples/ordernow/)) is a demo 10-minute
  grocery app built on it, running **at the same time as BiteRush**: customers
  see products and "Delivery in N minutes", its backend picks the fastest dark
  store that has the goods. Two platforms, two isolated fleets, one engine.

### Phase 3: several dispatch instances

- `job-events` is keyed by zone; each dispatch instance owns some of its
  partitions (= zones). A crashed instance's partitions move to the others
  after Kafka's 10 s session timeout; they reload the open jobs from
  PostgreSQL.
- **Fencing:** each change of owner bumps the partition's epoch; every
  owner-only write re-checks it (`FOR SHARE`) in the same transaction, so an
  instance that was paused can never make a stale assignment.
- Rider answers are keyed by rider, so a stateless consumer group applies
  them and tells the zone's owner through the outbox.
- **Batched optimal matching:** each instance collects jobs for 2 s and
  assigns them together with the Hungarian algorithm (written from
  scratch, checked against brute force) on real road travel times.
- Details: [0007](docs/decisions/0007-distributed-dispatch.md),
  [0008](docs/decisions/0008-batched-matching.md) · measured:
  [failover](docs/results/phase3-failover.md),
  [matching](docs/results/phase3-matching.md).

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
