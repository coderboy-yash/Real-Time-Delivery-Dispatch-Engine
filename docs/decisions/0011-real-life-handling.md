# 0011 — Handling real-life failures and busy hours

Status: accepted

## Problem

The happy path (order → offer → accept → deliver) worked, but a run of
real-life scenarios (`make scenarios`) and hands-on demos showed orders
getting stuck, starved or delayed when something went wrong:

- a rider's phone dies after accepting; or their app restarts and forgets the trip;
- the engine is busy (slow routing), and an offer's expiry timer event is dropped;
- more orders than free riders at lunch, or in rain;
- slow routing blocks order creation and quotes.

## Decision

Every order must end in a clear state, within a known time, with a message
someone can act on.

| Situation | Handling | Where |
|---|---|---|
| Rider silent 60 s before pickup | Release the job and offer it to another rider; the reason goes in the timeline | `dispatch.watchActive` |
| Rider silent after pickup | Keep the job and flag it for support once (stored in the timeline, so a restart doesn't repeat it) | `Store.NoteOnce` |
| Rider online but not at the pickup 15 min after their ETA | Reassign | `StallAfter` |
| Rider app reconnects mid-trip | The gateway sends `ActiveTrip`, and the app resumes | `gateway.resume` |
| Offer expiry event lost | Once-a-second sweep expires offers more than 5 s overdue | `retryDue` |
| More orders than riders | Every waiting order joins every 2 s batch; waiting time weighs 2× in the matching cost (up to 10 min), so older orders are served first | `matchBatch` |
| Nobody free in time | `UNASSIGNED` after the order's `searchTimeoutS` (60–1800 s, default 300). After 90 s the tracking page says partners are busy | API + tracking page |
| Rain / traffic | The operator sets a factor (×1.3, ×1.6) that stretches offer ETAs, quotes, customer ETAs, late alerts and time limits | `internal/conditions` |
| Slow routing | Create orders without waiting (150 ms budget, then fill in the route later); cache quotes with singleflight | `jobsapi` |

## Why these choices

- **Waiting-time credit instead of strict FIFO:** FIFO ignores distance and
  sends far riders; pure minimum distance starves old orders. Treating each
  second waited as two seconds of pickup time is simple and bounded, and a
  test pins the behaviour.
- **A factor for weather, not live traffic:** OpenStreetMap-based routing has
  no live traffic, and live traffic APIs are paid. An operator-set factor is
  honest, free, and easy to explain to customers.
- **Polling the clients' fate, no webhooks yet:** the demo clients poll job
  status. Webhooks are the natural next step.

## Consequences

- Every order ends as `DELIVERED`, `CANCELLED` or `UNASSIGNED` within known time limits.
- Tests: `TestLostRider`, `TestStalledRider`, `TestLostExpiryTimerIsSwept`,
  `TestSupportFlagSurvivesRestart`, `TestBatchServesLongestWaitingFirst`,
  `TestSearchTimeout`, `TestRainStretchesEstimates`, `TestOpsAlert`.
