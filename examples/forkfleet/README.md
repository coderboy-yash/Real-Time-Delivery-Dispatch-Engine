# ForkFleet — a demo food-delivery platform on Dispatch Engine

ForkFleet is a **fictional** food-delivery brand. It shows what integrating
Dispatch Engine looks like from the platform's side. It has two front-ends:

| | URL | Who uses it |
|---|---|---|
| **Customer UI** | http://localhost:5175/#/ | customers: pick a restaurant, order, watch the delivery |
| **Admin** | http://localhost:5175/#/admin/restaurants | ForkFleet staff: restaurants and menus, delivery partners and their shifts, orders |

ForkFleet owns all of its data — restaurants, menus, drivers (with phone
numbers), customers, orders — in its own backend (`server/`, JSON files in
`.data/`). Dispatch Engine stores none of it. The integration is three calls:

1. **Driver starts a shift** (Admin → Delivery partners → Start shift):
   `POST /v1/agents/tokens` with the driver's ForkFleet ID, name and vehicle.
   The token goes to the driver's phone, which connects to the Rider Stream.
   In this demo the simulator plays the phones (`PUT /fleet/drivers` on the
   simulator) and drives exactly these drivers, around their zone.
2. **Customer places an order**: `POST /v1/jobs` — pickup = the restaurant
   (location, name, ID), drop = the customer.
3. **Order page**: `POST /v1/jobs/{id}/tracking`, then
   `<dispatch-tracking token="…">`. The live map, the partner's vehicle moving
   along the road, and the ETA are Dispatch Engine's. ForkFleet's site has no
   map code.

```
Customer UI ─┐                        ┌─ POST /v1/jobs, /v1/jobs/{id}/tracking
Admin UI ────┼─► ForkFleet backend ───┤
             │   (restaurants,        └─ POST /v1/agents/tokens ─► drivers' phones (simulator)
             │    drivers, orders)
             └─ <dispatch-tracking> ──────► Dispatch Engine tracking page
```

## Run

From the repository root: `make web-install` once, then `make dev`. On first
start ForkFleet seeds 8 restaurants and 18 drivers (on shift), registers a
sandbox app and keeps its keys in `.data/keys.json` (git-ignored; sign in to
the Dispatch Engine Partner Console with that secret key to see ForkFleet
from the engine's side). Delete `.data/` to start over.

| Setting | Default |
|---|---|
| `DISPATCH_URL` | `http://127.0.0.1:8080` |
| `FORKFLEET_SECRET_KEY` | registers a sandbox app if unset |
| `SIMULATOR_URL` | `http://127.0.0.1:8091` (`""` = no simulated phones) |
| `VITE_DISPATCH_ORIGIN` (website) | `http://localhost:5173` — where the widget is served |

## Vehicle image

The tracking map draws a built-in side-view vehicle. To use your own, put a
transparent PNG facing **left** at `web/public/embed/vehicles/scooter.png`
(also `bike.png`, `bicycle.png`, `car.png`) in the Dispatch Engine web app —
use only images you have the rights to publish.

Node 20+, no dependencies for the backend; React + Tailwind for the website.
