# ForkFleet — a demo food-delivery site on Dispatch Engine

ForkFleet is a **fictional** food-delivery brand. It shows what integrating
Dispatch Engine looks like from the platform's side:

- ForkFleet owns its restaurants, menus, customers, carts and orders
  (`server/restaurants.json`, `server/server.mjs`). Dispatch Engine stores
  none of them.
- For each order, ForkFleet's backend makes **one call** to create a delivery
  job — pickup = the restaurant (location, name, ID), drop = the customer —
  and **one call** for a tracking link.
- The order page embeds Dispatch Engine's tracking widget. ForkFleet's
  website has **no map code**: the map, the delivery partner and the ETA are
  rendered by Dispatch Engine.

```
Customer's browser ──► ForkFleet website (5175) ──► ForkFleet backend (8095)
        │                                                │  secret key
        │                                                ├─ POST /v1/jobs            {pickup, drop}
        │                                                └─ POST /v1/jobs/{id}/tracking
        └── <dispatch-tracking token="tt_…"> ──► Dispatch Engine tracking page (5173)
```

Delivery partners are simulated: the backend asks the local simulator to run
80 drivers as ForkFleet's own (each logged in with a token from
`POST /v1/agents/tokens`, like a real rider app).

## Run

From the repository root, `make web-install` once, then `make dev` starts
everything, ForkFleet included. Open http://localhost:5175, pick a
restaurant, add dishes, place the order and watch it.

On first start the backend registers a sandbox app called ForkFleet and keeps
its keys in `examples/forkfleet/.data/keys.json` (git-ignored) — sign in to
the Partner Console (http://localhost:5173/#/partner) with that secret key to
see ForkFleet's drivers and jobs.

| Setting | Default |
|---|---|
| `DISPATCH_URL` | `http://127.0.0.1:8080` |
| `FORKFLEET_SECRET_KEY` | registers a sandbox app if unset |
| `FORKFLEET_SIM_RIDERS` | `0` (`make dev` uses 80) |
| `VITE_DISPATCH_ORIGIN` (website) | `http://localhost:5173` — where the widget is served |

Node 20+, no dependencies for the backend; React + Tailwind for the website.
