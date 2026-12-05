# Product: Dispatch Engine

**Real-time rider dispatch as an API.** Any platform that moves things or
people with a fleet of riders — food delivery, quick commerce, ride-hailing,
parcels — has to solve the same hard problem: *which rider gets this job,
right now, without ever double-booking a rider or losing a job when servers
fail.*

It is the problem behind every order on platforms like **Swiggy, Zomato,
Zepto, Blinkit, Uber, Ola and Rapido**: each of them runs a system like this
internally. Dispatch Engine solves it once, as infrastructure. A platform connects its
rider app and its backend; Dispatch Engine does live tracking, matching and
offer management.

## Who it is for

| Platform type | Examples | Job | What dispatch must get right |
|---|---|---|---|
| Food delivery | Swiggy, Zomato | Restaurant → customer | Rider reaches the restaurant as the food is ready |
| Quick commerce | Zepto, Blinkit | Dark store → home in minutes | Lowest pickup time, many short trips |
| Ride-hailing (bike, auto, cab) | Uber, Ola, Rapido | Passenger pickup → drop | Fast pickup, fair offers, no double booking |
| Parcel / logistics | Porter, Dunzo | Hub or seller → address | Throughput across a city |

*Company names are examples of the kind of platform this is for; this is an
independent project, not affiliated with or used by them.*

Each platform is a **tenant**: its drivers and jobs are isolated from every
other tenant. The engine stores no master data — restaurants, customers and
drivers stay in the platform's systems and arrive with each request.

## How a platform integrates

```
 Platform's rider app  ── Rider Stream API (gRPC) ──►  Dispatch Engine
   GPS every few seconds, receives job offers, accepts/rejects

 Platform's backend    ── Jobs API (REST)  ──────────►  Dispatch Engine
   "dispatch this order"                     ◄── Webhooks: offered,
                                                 assigned, picked up, delivered
```

| Interface | Status |
|---|---|
| **Rider Stream API** — one gRPC stream per rider: location in, offers out | Live (v0.1) |
| **Live operations console** — every rider on a city map, pipeline health | Live (v0.1) |
| **Tenants and API keys** — isolated fleets per platform, keys per tenant | Live |
| **Driver tokens** — the platform's own drivers log in with signed tokens; no driver records kept; instant blocking | Live |
| **Tracking widget** — per-job tracking token, embeddable live map with driver and ETA | Live |
| **Delivery quotes** — fastest pickup for a customer right now (dark stores, quick commerce) | Live |
| **Jobs API** — REST, idempotent `POST /v1/jobs`, OpenAPI spec | Live |
| **Webhooks** — signed (HMAC), retried, delivered at least once | Next |
| **Dispatch policies per tenant** — vehicle type, max pickup ETA, offer timeout, batching window | Next |

## What makes it production-grade

- **Correct under failure.** Regions of the city are owned by one dispatch
  instance at a time; ownership moves automatically when an instance dies;
  fencing (region epochs) stops a paused instance from making stale
  assignments.
- **No lost jobs, no double booking.** Transactional outbox, idempotent
  consumers, rider leases with expiry, conditional assignment.
- **Better matches than nearest-rider.** Jobs are batched per region for a
  couple of seconds and matched optimally on real road travel times.
- **Measured, not claimed.** Throughput, latency and recovery times come
  from load tests and failure tests in this repo.

## Scope of this repository

This is the engine and a local sandbox: everything runs on one machine
with Docker Compose, on OpenStreetMap data for Bengaluru, with simulated
riders. It is not a hosted service.
