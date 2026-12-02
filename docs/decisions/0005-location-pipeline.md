# 0005 — Location pipeline: correct under duplicates, reordering and crashes

Status: accepted · Phase 1

## Flow

```
rider app --gRPC stream--> gateway --Kafka rider-locations (key = rider)--> location --> Valkey
```

## Problems and how each is handled

| Problem | Handling |
|---|---|
| Kafka redelivers a message (crash, rebalance) | Each rider's newest device time (`ts`) is stored; an update with `ts` ≤ stored is ignored. Re-applying is harmless. |
| An old update arrives after a newer one | Same rule. Tested: a late update cannot move a rider back to an old region. |
| Rider crosses into a new region | One Lua script removes them from the old region and adds them to the new one atomically — no reader ever sees them in two regions. |
| Location service crashes mid-batch | Offsets are committed only after Valkey has the batch. On restart the batch is read again (at-least-once) and the `ts` rule makes that safe. |
| Partitions move between instances mid-batch | Rebalances are blocked while a batch is processed (`BlockRebalanceOnPoll`), then allowed after the commit. |
| A malformed message | Counted and skipped. A "poison pill" must never stop a partition forever. |
| Valkey briefly unavailable | Batch retried with exponential backoff (5 tries); then the service exits and restarts clean. Nothing is committed, so nothing is lost. |
| Many updates per rider in one batch | Coalesced to the newest per rider before writing — fewer writes when catching up. |
| Rider goes silent | A sweeper removes riders not heard from for 30 s. "Heard from" uses **server** time, so a wrong phone clock can't make a rider look offline. The sweep is one atomic script, safe to run on every instance at once. |
| Kafka slower than riders | The gateway's producer buffer is bounded. When full, publishing blocks, the stream slows, gRPC flow control slows the client. Memory stays bounded. |

## Two clocks

- **Device time** (`recorded_at`) orders updates for one rider: it reflects
  when the GPS fix was taken, even if the network delayed it.
- **Server time** (`received_at`) decides liveness: device clocks can be
  wrong, the server's is ours.

The gateway rejects device times more than 30 s in the future or older
than 60 s, which limits how far a broken clock can mislead ordering.

## Parallelism with per-rider order

A batch is split into shards by `hash(rider) mod N`, each shard written as
one pipelined Valkey round-trip, all shards in parallel. A rider is always in
the same shard, so their updates never race with each other.

## Valkey layout

```
rider:<id>           HASH  lat, lng, ts, region, seen      (expires after 1 h)
geo:region:<region>  GEO   riders in that region           (GEOSEARCH)
riders:seen          ZSET  rider -> last server time heard  (offline sweep, count)
geo:regions          SET   regions that have had riders
```

Limitation: the Lua scripts build region keys internally. That is fine on a
single Valkey node. Valkey Cluster would need every key passed explicitly and
in one hash slot (e.g. `{region}` hash tags) — a deliberate simplification.

## Alternatives considered

- **Key rider-locations by region** — loses per-rider order across region
  changes (see 0004).
- **Store positions in PostgreSQL** — thousands of writes per second for data
  that is stale in seconds; Valkey is in-memory and has geo search built in.
- **No coalescing** — correct, but wastes writes when a consumer catches up
  after a pause.
