# Real-Time Delivery Dispatch Engine

A real-time delivery dispatch backend in Go: the system that decides **which
delivery rider gets each order**, the way food-delivery and ride-hailing
platforms do.

It tracks thousands of riders streaming GPS, matches orders to riders by real
road travel time, and is built to keep working when parts of it fail: no lost
orders and no rider assigned twice, even when servers crash.

> Status: under construction. Phase 0 (foundation).

## Run it locally

Requirements: Docker (with Compose), Go 1.26+, Node.js 20+, `osmium-tool`, `pmtiles`.

```sh
make tiles     # download OpenStreetMap data for Bengaluru, build routing tiles
make basemap   # download the background map for the demo UI
make up        # start PostgreSQL, Valkey, Kafka and Valhalla
make demo      # start the demo API and the UI (http://localhost:5173)
```

## Stack

Go · Apache Kafka · PostgreSQL · Valkey · Valhalla · OpenStreetMap · gRPC ·
React + MapLibre. Everything is open source and runs locally.

## Data

Map data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright),
available under the Open Database License (ODbL). Background map tiles from
[Protomaps](https://protomaps.com).
