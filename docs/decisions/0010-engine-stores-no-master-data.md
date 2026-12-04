# 0010 — The engine stores no master data

Status: accepted · supersedes the agents table of [0009](0009-agents-and-tenant-isolation.md) and the sites registry

## Problem

Steps P.3 and P.4 made Dispatch Engine keep a copy of each platform's
drivers (name, phone, vehicle) and restaurants ("sites"). That makes the
engine a second system of record: platforms must sync their data into it,
it drifts from their real records, and the engine holds personal data it
does not need.

## Decision

Dispatch Engine is only an engine. The platform owns its restaurants,
stores, customers and drivers, and sends what a delivery needs with each
request.

| Data | Kept by the engine | How it arrives |
|---|---|---|
| Restaurant / store | no | the job's `pickup`: `{lat, lng, name, ref}` |
| Customer | no | the job's `drop`: `{lat, lng, name, ref}` |
| Driver | only while online, in Valkey, expiring | the platform's driver ID, name and vehicle inside the signed login token |
| Job | while active, then 7 days | `POST /v1/jobs`; finished jobs are purged hourly (`JOB_RETENTION`) |
| App, API keys | yes | keys as SHA-256 hashes |

**Drivers.** `POST /v1/agents/{id}/token` — `id` is the platform's own
driver ID — returns `at_<claims>.<HMAC>` with app, driver ID, name, vehicle
and expiry (24 h default, 30 days max). The gateway verifies it with no
database call, stores the display details in `agentinfo:<rider>` (24 h TTL)
and the live position as before. Inside the engine a driver is
`<appID>/<driverID>`: two platforms may both have a driver "17".

**Blocking** without a directory: `agentblock:<rider>` with a TTL equal to
the longest token lifetime (so every token issued before the block has
expired when it lapses), a per-app ZSET for listing, and the pub/sub kick
from 0009. The gateway checks it on connect, dispatch when choosing
candidates.

**Jobs** keep the platform's pickup/drop names and refs (names are shown on
the customer's tracking page; refs come back to the platform). Offers and
the job timeline are deleted with the job (`ON DELETE CASCADE`); published
outbox rows and dedup records older than the window go too.

**Tracking** is the engine's: the platform asks for a per-job tracking token
and embeds `<dispatch-tracking>`; the hosted page shows the pickup name from
the job and the driver's first name and vehicle from their token.

## Alternatives considered

- **Keep a driver/site directory, optional.** Two ways to do one thing, and
  the engine still ends up holding personal data for those who use it.
- **Platforms sign driver tokens themselves.** One less API call per shift,
  but every platform must guard a signing secret and handle key rotation.
- **Keep jobs forever.** Useful for analytics, but that history belongs to
  the platform (it has the orders); the engine needs jobs only to dispatch
  safely — retries, failover, no double assignment, idempotency.

## Consequences

- `GET /v1/agents` lists drivers online now (and blocked ones), not a roster.
- A driver's name is known only while they are recently online; after that,
  tracking shows "your delivery partner".
- Idempotency keys are honoured for the retention window only.
- Migration 0006 drops the `agents` and `sites` tables (copying site names
  into existing jobs first).
