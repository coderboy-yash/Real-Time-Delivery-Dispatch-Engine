# Real-Time Delivery Dispatch Engine

**Real-time rider dispatch as an API**, in Go: the system that decides
**which rider gets each order** — the problem behind every order on
platforms like Swiggy, Zomato, Zepto, Uber and Rapido. Built as a
multi-tenant engine that any such platform could plug its rider app and
backend into ([product overview](docs/product.md)).

It tracks thousands of riders streaming GPS, matches orders to riders by real
road travel time, and is built to keep working when parts of it fail: no lost
orders and no rider assigned twice, even when servers crash.

> **Status:** Phase 1 (live rider locations) — thousands of simulated riders
> stream GPS through gRPC → Kafka → Valkey and appear live on the map.
> Next: Phase 2, orders and offers.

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

Pick a fleet size (100 – 1,000 riders, in steps) in the console's sandbox fleet panel.

Other useful commands: `make check-valhalla` (a real route and travel-time
matrix in Bengaluru), `make test` (all tests, including end-to-end tests that
start Kafka and Valkey in Docker), `make measure` (throughput at 200 / 600 / 1,000
riders).

`make help` lists every command.

## Architecture

See [docs/decisions/0001-architecture.md](docs/decisions/0001-architecture.md).
Every major design choice has a short note in [docs/decisions/](docs/decisions/).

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
