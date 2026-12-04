# 0009 — Agents, agent tokens and tenant isolation

Status: accepted · Platform step P.2/P.3 — the agents table and CRUD API were replaced by token-only drivers in [0010](0010-engine-stores-no-master-data.md); tokens, isolation and kicks stand.

## Problem

Many platforms share one engine. A platform's job must only ever go to that
platform's own riders, and a rider app must not be able to claim to be a
rider of another platform (or a different rider of the same one).
Previously a rider connected with `Hello{rider_id}`: anyone could claim any
ID, and every rider was in one shared pool.

## Decision

**Agents.** Each app registers its riders as agents (`POST /v1/agents`, or
`/v1/agents/bulk` to upsert up to 500 by the platform's own `externalId`).
The agent ID (`agt_…`) is the rider ID everywhere else.

**Agent tokens** are self-contained and signed:

    at_<base64url({"a": appID, "g": agentID, "e": expiry})>.<base64url(HMAC-SHA256)>

- The jobs service issues them; the gateway verifies them on `Hello` with
  the shared `AGENT_TOKEN_SECRET`, with no database call per connect
  (thousands of riders reconnect at once after a deploy or network blip).
- Constant-time comparison (`hmac.Equal`); changing any byte of the claims
  breaks the signature. 30-day expiry.
- The gateway takes app and rider ID **from the token**, never from the
  client, and stamps `app_id` on every location event.

**Immediate revocation** despite self-contained tokens: deactivating an
agent adds it to a Valkey set `agents:inactive` (checked by the gateway on
connect and by dispatch when picking candidates) and publishes
`agentkick:<id>`; the gateway holding that rider's stream closes it with
`PERMISSION_DENIED`. Measured locally: the stream ends within a second.

**Isolation by construction.** Live positions are indexed per app:
`geo:<app>:<region>` instead of `geo:<region>`. The dispatch engine's
"riders near the pickup" query reads only `geo:<job's app>:<zone>`, so
another app's rider is not filtered out — it is never looked at. A test
places another app's rider 30 m from the pickup (and the job's own rider
1 km away) and checks the offer goes to the own rider; live, 16 jobs over two
apps had 0 cross-app assignments.

## Alternatives considered

- **JWT library.** Same idea, more surface (algorithm negotiation, `none`
  pitfalls). Our token has one fixed algorithm and three claims; the
  standard library's `crypto/hmac` is enough and easier to audit.
- **Opaque tokens looked up in Postgres on each connect.** Simple
  revocation, but puts the database in the reconnect path of every rider.
- **One shared geo index, filter by app afterwards.** Works, but a busy
  platform's riders would crowd the nearest-N results of a small one, and a
  missed filter would leak across tenants. Separate keys make the safe path
  the only path.

## Consequences

- One secret must be shared by the jobs service and the gateway (rotating
  it invalidates all tokens; key IDs for rotation can be added to the
  claims later).
- `Hello{rider_id}` without a token works only with `ALLOW_ANONYMOUS=true`
  (tests), as the sandbox app.
- The simulator now provisions its riders through the public Agents API and
  logs in with their tokens — the same path a real rider app takes. Any app
  can run a simulated fleet of its own agents from the Partner Console
  (all fleets together capped at 1,000 riders).
