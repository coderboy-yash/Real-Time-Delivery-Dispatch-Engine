# Real-Time Delivery Dispatch Engine

[![CI](https://github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/actions/workflows/ci.yml/badge.svg)](https://github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Real-time rider dispatch as an API**, in Go: the system that decides
**which rider gets each order**, the problem behind every order on platforms
like Swiggy, Zomato, Zepto and Blinkit. It is a multi-tenant engine that any
delivery platform can plug its backend and rider app into
([product overview](docs/product.md)).

It tracks riders streaming GPS, matches orders to riders by real road travel
time, shows customers and operations staff live maps, and keeps working when
parts of it fail: no lost orders and no rider assigned twice, even when
servers crash.

![A customer tracking their BiteRush order: the rider's scooter moves along the road route](docs/screenshots/biterush-tracking.jpg)

🎬 **[Watch the 75-second showcase](docs/demo/dispatch-engine-showcase.mp4)**: what the engine is, how any app plugs into it, a live BiteRush order from placement to delivery (rides at 8×), and every client, admin and engine screen. Short version: [40-second order demo](docs/demo/biterush-order-to-delivery.mp4).

## Highlights

- **Distributed dispatch:** three dispatch instances split the city by Kafka
  partition. Failover takes about 10 s, and **fencing epochs** stop a paused
  instance from making stale assignments.
- **Optimal batched matching:** every 2 s, waiting orders are matched to free
  riders with the **Hungarian algorithm** (written from scratch) on Valhalla
  road times. Pickup time is 11 % lower than greedy at a lunch-rush hotspot.
  Orders that have waited longer are preferred, so none starve.
- **Correct under failure:** transactional outbox, idempotent consumers,
  `Idempotency-Key`, conditional status updates, and a partial unique index so
  a rider can never hold two jobs.
- **Real-life handling:**
  - a rider who goes offline is replaced, or flagged for support after pickup;
  - a stalled rider is reassigned;
  - a rider app that restarts resumes its trip;
  - offers that expire are swept up;
  - when all riders are busy, orders queue with a per-order time limit and a
    clear message to the customer;
  - in rain or traffic, every estimate is stretched by a factor.
- **Multi-tenant platform API:** Stripe-style API keys, rate limits, signed
  driver tokens (the engine stores no master data), quotes for dark stores, an
  embeddable tracking widget, and a hosted **Live ops** board with
  needs-attention alerts.
- **Two demo platforms on one engine:** **BiteRush** (food, Swiggy-style) and
  **OrderNow** (10-minute groceries from dark stores, Blinkit-style). Each has
  its own fleet, and neither can see the other's riders.
- **Everything open source and local:** Go, Kafka, PostgreSQL, Valkey,
  Valhalla on OpenStreetMap, React and MapLibre. No paid APIs.

### Measured (one laptop, all services plus 300 simulated riders)

| Check | Result |
|---|---|
| 300 orders in a burst (40 at a time) | all accepted, about 80 orders/s |
| 50 retries with the same Idempotency-Key | exactly 1 job |
| Rider vanishes after accepting | job given to another rider in about 90 s |
| 30 orders at once against 18 riders | all accepted in 0.4 s; 18 assigned within 30 s, the rest queued |
| 200 delivery-time quotes, 50 at a time | p50 39 ms (cached) |
| 100 customers open one tracking link | p95 245 ms |
| Two platforms at once | 0 orders given to the other platform's rider |
| Database invariants after the run | no rider with 2 jobs, nothing stuck, outbox drained |

`make scenarios` re-runs these checks against the running stack.

## Screenshots

Everything below runs locally on one laptop, with open-source map data.

### Dispatch Engine: the engine's own console

| | |
|---|---|
| <img src="docs/screenshots/engine-platform.jpg" alt="Platform page" width="100%"><br>**Platform: infrastructure health, throughput, rain mode, dispatch cluster** | <img src="docs/screenshots/engine-clients.jpg" alt="Clients page" width="100%"><br>**Clients: each platform's keys, riders and jobs** |
| <img src="docs/screenshots/engine-clients-job.jpg" alt="Job timeline" width="100%"><br>**Every job's dispatch timeline: offers, timeouts, pickup, delivery** | <img src="docs/screenshots/engine-docs.jpg" alt="Docs quickstart" width="100%"><br>**Docs: quickstart and integration guides** |
| <img src="docs/screenshots/engine-docs-busy.jpg" alt="Busy riders docs" width="100%"><br>**Docs: busy riders and bad weather** | <img src="docs/screenshots/engine-docs-api.jpg" alt="API reference" width="100%"><br>**API reference, generated from the OpenAPI spec** |

### BiteRush: demo food-delivery platform (Swiggy-style)

| | |
|---|---|
| <img src="docs/screenshots/biterush-home.jpg" alt="BiteRush home" width="100%"><br>**Home** | <img src="docs/screenshots/biterush-home-2.jpg" alt="Restaurant list" width="100%"><br>**Restaurants with offers and real food photos** |
| <img src="docs/screenshots/biterush-restaurant.jpg" alt="Restaurant menu" width="100%"><br>**Restaurant menu** | <img src="docs/screenshots/biterush-checkout.jpg" alt="Checkout" width="100%"><br>**Checkout: delivery radius, offers, bill** |
| <img src="docs/screenshots/biterush-tracking.jpg" alt="Live tracking" width="100%"><br>**Live tracking (hosted by the engine, embedded)** | <img src="docs/screenshots/biterush-admin-liveops.jpg" alt="Admin Live ops" width="100%"><br>**Admin → Live ops: every rider and order, with alerts** |
| <img src="docs/screenshots/biterush-admin-restaurants.jpg" alt="Admin restaurants" width="100%"><br>**Admin → Restaurants** | <img src="docs/screenshots/biterush-admin-menu.jpg" alt="Admin menu editor" width="100%"><br>**Admin → Menu editor** |
| <img src="docs/screenshots/biterush-admin-drivers.jpg" alt="Admin delivery partners" width="100%"><br>**Admin → Delivery partners and shifts** | <img src="docs/screenshots/biterush-admin-orders.jpg" alt="Admin orders" width="100%"><br>**Admin → Orders with live delivery status** |

### OrderNow: demo 10-minute grocery app on dark stores (Blinkit-style)

| | |
|---|---|
| <img src="docs/screenshots/ordernow-home.jpg" alt="OrderNow home" width="100%"><br>**Home: delivery time from the fastest dark store** | <img src="docs/screenshots/ordernow-category.jpg" alt="Category" width="100%"><br>**Aisle view** |
| <img src="docs/screenshots/ordernow-cart.jpg" alt="Cart" width="100%"><br>**Cart and bill** | <img src="docs/screenshots/ordernow-tracking.jpg" alt="Tracking" width="100%"><br>**Order tracking (same engine widget, OrderNow's colours)** |
| <img src="docs/screenshots/ordernow-admin-liveops.jpg" alt="OrderNow Live ops" width="100%"><br>**Admin → Live ops across all dark stores** | |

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
- **Live ops** for each platform's staff: http://localhost:5175/#/admin/live
  (BiteRush) and http://localhost:5176/#/admin (OrderNow).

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

### Real-life handling

What happens when things go wrong ([0011](docs/decisions/0011-real-life-handling.md)):

| Situation | What the engine does |
|---|---|
| All riders busy | The order is accepted and waits. Every 2 s all waiting orders are matched, longest-waiting first, and the search widens from 3 to 5 to 8 km. After `searchTimeoutS` (set per order by the platform, default 5 min) it becomes `UNASSIGNED`. After 90 s the customer sees "partners nearby are busy, still trying for N min". |
| Rain or heavy traffic | The operator sets conditions to rain (×1.3) or heavy rain (×1.6). Offer ETAs, quotes, customer ETAs, late alerts and time limits all stretch, and customers see a rain notice. |
| Rider's phone dies | After 60 s of silence before pickup, the job goes to another rider. After pickup it stays with the rider and is flagged for support once, even across restarts. |
| Rider online but not moving | If they haven't reached the pickup 15 min after their ETA, the job is reassigned. |
| Rider app restarts mid-trip | The gateway sends `ActiveTrip` on reconnect, and the app resumes. |
| Dispatch busy, expiry timer lost | A periodic sweep expires any offer more than 5 s overdue. |
| A retried request reuses a key for a different order | 422. The same key always means the same order. |
| Routing slow or down | Orders are created anyway, and the route is filled in later. Quotes fall back to estimates and are marked `estimated`. |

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

About 15k lines of Go with 36 test files: unit tests, plus integration and
end-to-end tests against real PostgreSQL, Valkey and Kafka in Docker. Run
`make test`.

## Data

Map data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright),
available under the Open Database License (ODbL). Background map tiles from
[Protomaps](https://protomaps.com).

## License

[MIT](LICENSE) for the code. Map data stays under ODbL (above); photo credits are listed in each demo app.
