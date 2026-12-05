# OrderNow — a demo 10-minute grocery app on Dispatch Engine

OrderNow is a **fictional** quick-commerce brand that runs **alongside
BiteRush** (food delivery) on the same Dispatch Engine — two platforms, two
isolated rider fleets, one engine. Customers see products and a delivery time,
never a store. Behind the scenes OrderNow runs six dark stores across
Bengaluru, each with its own stock and three riders waiting outside.

How it uses Dispatch Engine:

1. **Choosing the store** — for the customer's address, OrderNow sends the dark
   stores within 4 km to `POST /v1/quotes`. Dispatch Engine answers, per store,
   how soon one of *OrderNow's own* free riders could reach it and the road time
   on to the customer. OrderNow adds two minutes of packing and shows "Delivery
   in N minutes"; the catalogue is that store's stock.
2. **Placing the order** — quote again, take the fastest store that has every
   item, then `POST /v1/jobs` with that store as the pickup (named "OrderNow",
   so the store stays invisible) and the customer as the drop.
3. **Tracking** — `POST /v1/jobs/{id}/tracking` and `<dispatch-tracking>` on the
   order page.

Stores, stock, products, riders and orders live only in OrderNow's backend
(`server/`, JSON files in `.data/`). Riders' phones are simulated: each logs in
with a token issued for its OrderNow rider ID and waits near its store.

Run: `make web-install` once, then `make dev`; open http://localhost:5176
(BiteRush is on http://localhost:5175 at the same time). "Cousin — Yelahanka"
is outside every store's radius, to show the not-serviceable state. Product
photos: Wikimedia Commons, free licences, see the site's Photo credits page.
