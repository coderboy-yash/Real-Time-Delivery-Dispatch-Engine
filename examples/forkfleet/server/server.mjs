// ForkFleet — a fictional food-delivery platform, built on Dispatch Engine.
//
// This is ForkFleet's own backend: it owns restaurants, menus, customers,
// carts and orders — Dispatch Engine stores none of them. Delivery is the one thing it does NOT run itself: every order
// becomes a Dispatch Engine job (restaurant -> customer), and Dispatch
// Engine finds, offers, assigns and tracks the delivery partner. Even the
// live-tracking map is Dispatch Engine's: we only pass the customer a
// tracking token for its embeddable widget.
//
// No dependencies: Node 20+ (built-in fetch and http).
//
// Settings (environment variables):
//   PORT                   default 8095
//   DISPATCH_URL           Dispatch Engine API (default http://127.0.0.1:8080)
//   FORKFLEET_SECRET_KEY   ForkFleet's secret key; if unset, the server registers
//                          a sandbox app on first start and keeps its keys in .data/
//   SIMULATOR_URL          simulator control API (default http://127.0.0.1:8091)
//   FORKFLEET_SIM_RIDERS   simulated delivery partners to run as ForkFleet's own
//                          agents (default 0 = none; the demo uses 80)

import http from "node:http";
import { randomUUID } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { Dispatch, DispatchError } from "./dispatch.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const dataDir = join(here, "..", ".data");
const PORT = Number(process.env.PORT ?? 8095);
const DISPATCH_URL = process.env.DISPATCH_URL ?? "http://127.0.0.1:8080";
const SIMULATOR_URL = process.env.SIMULATOR_URL ?? "http://127.0.0.1:8091";
const SIM_RIDERS = Number(process.env.FORKFLEET_SIM_RIDERS ?? 0);

const restaurants = JSON.parse(readFileSync(join(here, "restaurants.json"), "utf8"));
const byId = new Map(restaurants.map((r) => [r.id, r]));

// ---- Pricing (ForkFleet's business, not Dispatch Engine's) ------------------

const DELIVERY_RADIUS_M = 7000;
const PLATFORM_FEE = 5;

function distanceM(a, b) {
  const R = 6371000, rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad, dLng = (b.lng - a.lng) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

function deliveryFee(m) {
  return 25 + Math.max(0, Math.ceil((m - 3000) / 1000)) * 8;
}

// ---- Orders (in memory, saved to .data/orders.json) ---------------------------

const ordersFile = join(dataDir, "orders.json");
const orders = new Map(existsSync(ordersFile) ? JSON.parse(readFileSync(ordersFile, "utf8")).map((o) => [o.id, o]) : []);
const saveOrders = () => writeFileSync(ordersFile, JSON.stringify([...orders.values()], null, 1));

// ---- Startup: credentials, simulated fleet -----------------------------------

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function secretKey() {
  if (process.env.FORKFLEET_SECRET_KEY) return process.env.FORKFLEET_SECRET_KEY;
  const keysFile = join(dataDir, "keys.json");
  if (existsSync(keysFile)) return JSON.parse(readFileSync(keysFile, "utf8")).secretKey;
  const res = await new Dispatch({ baseUrl: DISPATCH_URL }).registerApp("ForkFleet");
  writeFileSync(keysFile, JSON.stringify({ appId: res.app.id, ...res.keys }, null, 2));
  console.log(`registered ForkFleet as ${res.app.id}; keys saved in examples/forkfleet/.data/keys.json`);
  return res.keys.secretKey;
}

/** Demo only: ask the local simulator to drive delivery partners as our own
 *  agents (a real platform's partners use its rider app instead). */
async function startFleet(key) {
  for (let i = 0; i < 30; i++) {
    try {
      const res = await fetch(`${SIMULATOR_URL}/fleet`, {
        method: "POST",
        headers: { Authorization: `Bearer ${key}`, "Content-Type": "application/json" },
        body: JSON.stringify({ count: SIM_RIDERS, jobsPerMinute: 0 }),
      });
      if (res.ok) return console.log(`simulator: ${SIM_RIDERS} delivery partners riding for ForkFleet`);
      console.warn("simulator:", res.status, (await res.text()).trim());
      return;
    } catch {
      await sleep(2000); // simulator not up yet
    }
  }
  console.warn("simulator not reachable; no simulated delivery partners");
}

async function boot() {
  mkdirSync(dataDir, { recursive: true });
  for (let attempt = 1; ; attempt++) {
    try {
      const key = await secretKey();
      const dispatch = new Dispatch({ baseUrl: DISPATCH_URL, secretKey: key });
      await dispatch.listJobs(); // the key works and the engine is up
      console.log("connected to Dispatch Engine");
      if (SIM_RIDERS > 0) void startFleet(key);
      return dispatch;
    } catch (e) {
      if (attempt % 5 === 1) console.warn(`waiting for Dispatch Engine at ${DISPATCH_URL}: ${e.message}`);
      await sleep(2000);
    }
  }
}

// ---- API for the ForkFleet website -------------------------------------------

function publicRestaurant(r, withMenu = false) {
  const { menu, ...rest } = r;
  return withMenu ? r : { ...rest, itemsCount: menu.reduce((n, s) => n + s.items.length, 0) };
}

/** Our order plus the delivery's stage (for our own order list). The live
 *  map and partner details are in Dispatch Engine's tracking widget. */
async function orderView(dispatch, o) {
  let status = null;
  try {
    status = (await dispatch.getJob(o.jobId)).status;
  } catch (e) {
    console.warn("dispatch lookup failed:", e.message);
  }
  const { jobId, ...order } = o;
  return { ...order, deliveryStatus: status };
}

function send(res, status, body) {
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(body));
}

async function readJSON(req) {
  let raw = "";
  for await (const chunk of req) {
    raw += chunk;
    if (raw.length > 32_768) throw new Error("body too large");
  }
  return JSON.parse(raw || "{}");
}

async function placeOrder(dispatch, body) {
  const r = byId.get(body.restaurantId);
  if (!r) return [404, { error: "restaurant not found" }];
  const a = body.address;
  if (!a || typeof a.lat !== "number" || typeof a.lng !== "number") return [422, { error: "choose a delivery address" }];
  const dist = distanceM(r.location, a);
  if (dist > DELIVERY_RADIUS_M) return [422, { error: `${r.name} doesn't deliver that far (${(dist / 1000).toFixed(1)} km)` }];

  const menu = new Map(r.menu.flatMap((s) => s.items).map((i) => [i.id, i]));
  const lines = [];
  for (const { id, qty } of body.items ?? []) {
    const item = menu.get(id);
    if (!item || !Number.isInteger(qty) || qty < 1 || qty > 20) return [422, { error: "invalid cart" }];
    lines.push({ id, name: item.name, price: item.price, qty, veg: item.veg });
  }
  if (lines.length === 0) return [422, { error: "your cart is empty" }];

  const itemTotal = lines.reduce((n, l) => n + l.price * l.qty, 0);
  const bill = {
    itemTotal,
    deliveryFee: deliveryFee(dist),
    platformFee: PLATFORM_FEE,
    taxes: Math.round(itemTotal * 0.05),
  };
  bill.total = bill.itemTotal + bill.deliveryFee + bill.platformFee + bill.taxes;

  const id = "FF" + randomUUID().replaceAll("-", "").slice(0, 10).toUpperCase();
  // The one integration call: deliver from our restaurant to our customer.
  const job = await dispatch.createJob({
    pickup: { lat: r.location.lat, lng: r.location.lng, name: r.name, ref: r.id },
    drop: { lat: a.lat, lng: a.lng, name: a.label || "Customer" },
    orderId: id,
  });
  // ...and a link so the customer can watch it.
  const link = await dispatch.createTrackingLink(job.id);
  const order = {
    id,
    restaurant: { id: r.id, name: r.name, area: r.area, location: r.location, prepMin: r.prepMin },
    lines,
    bill,
    address: { label: a.label ?? "", text: a.text ?? "", lat: a.lat, lng: a.lng },
    distanceM: Math.round(dist),
    jobId: job.id,
    trackingToken: link.token,
    placedAt: new Date().toISOString(),
  };
  orders.set(id, order);
  saveOrders();
  return [201, await orderView(dispatch, order)];
}

const dispatchReady = boot();

http
  .createServer(async (req, res) => {
    const url = new URL(req.url, "http://localhost");
    const path = url.pathname;
    try {
      if (req.method === "GET" && path === "/api/restaurants") {
        return send(res, 200, { restaurants: restaurants.map((r) => publicRestaurant(r)) });
      }
      let m = path.match(/^\/api\/restaurants\/([\w-]+)$/);
      if (req.method === "GET" && m) {
        const r = byId.get(m[1]);
        return r ? send(res, 200, publicRestaurant(r, true)) : send(res, 404, { error: "restaurant not found" });
      }
      const dispatch = await Promise.race([dispatchReady, sleep(3000).then(() => null)]);
      if (!dispatch) return send(res, 503, { error: "delivery service is starting; try again in a moment" });

      if (req.method === "POST" && path === "/api/orders") {
        const [status, body] = await placeOrder(dispatch, await readJSON(req));
        return send(res, status, body);
      }
      m = path.match(/^\/api\/orders\/(FF[A-Z0-9]+)(\/cancel)?$/);
      const order = m && orders.get(m[1]);
      if (m && !order) return send(res, 404, { error: "order not found" });
      if (req.method === "GET" && m && !m[2]) return send(res, 200, await orderView(dispatch, order));
      if (req.method === "POST" && m && m[2]) {
        await dispatch.cancelJob(order.jobId);
        order.cancelledAt = new Date().toISOString();
        saveOrders();
        return send(res, 200, await orderView(dispatch, order));
      }
      send(res, 404, { error: "not found" });
    } catch (e) {
      if (e instanceof DispatchError) {
        // e.g. 409 "can no longer be cancelled": pass the reason on.
        return send(res, e.status === 409 ? 409 : 502, { error: e.message });
      }
      console.error(e);
      send(res, 500, { error: "something went wrong" });
    }
  })
  .listen(PORT, "127.0.0.1", () => console.log(`ForkFleet backend on http://127.0.0.1:${PORT}`));
