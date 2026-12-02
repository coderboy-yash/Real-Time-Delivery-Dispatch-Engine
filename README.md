# Real-Time Delivery Dispatch Engine

A real-time delivery dispatch backend in Go: the system that decides **which
delivery rider gets each order**, the way food-delivery and ride-hailing
platforms do.

It tracks thousands of riders streaming GPS, matches orders to riders by real
road travel time, and is built to keep working when parts of it fail: no lost
orders and no rider assigned twice, even when servers crash.

> **Status:** Phase 0 (foundation) complete — infrastructure, routing on real
> Bengaluru roads, demo UI skeleton. Next: Phase 1, live rider locations.

## Run it locally

Requirements: Docker (with Compose), Go 1.26+, Node.js 22+,
[`osmium-tool`](https://osmcode.org/osmium-tool/),
[`pmtiles`](https://docs.protomaps.com/pmtiles/cli).

```sh
make tiles            # OpenStreetMap data for Bengaluru -> Valhalla routing tiles
make basemap          # background map, fonts and icons for the UI (offline)
make up               # PostgreSQL, Valkey, Kafka, Valhalla — waits until healthy
make check-valhalla   # a real route and travel-time matrix in Bengaluru
make web-install      # UI dependencies
make demo             # demo API + UI -> http://127.0.0.1:5173
```

`make help` lists every command.

## Architecture

See [docs/decisions/0001-architecture.md](docs/decisions/0001-architecture.md).
Every major design choice has a short note in [docs/decisions/](docs/decisions/).

## Stack

Go · Apache Kafka (KRaft) · PostgreSQL · Valkey · Valhalla · OpenStreetMap ·
gRPC / Protocol Buffers · React + TypeScript + MapLibre. Everything is open
source and runs locally with Docker Compose.

## Data

Map data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright),
available under the Open Database License (ODbL). Background map tiles from
[Protomaps](https://protomaps.com).
