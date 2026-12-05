// BiteRush — a fictional food-delivery platform, built on Dispatch Engine.
//
// This is BiteRush's own backend. It owns restaurants, menus, drivers,
// customers, carts and orders — Dispatch Engine stores none of them.
// Delivery is the one thing BiteRush does not run itself:
//   - an order becomes a Dispatch Engine job (restaurant -> customer, with
//     our names and IDs), plus a tracking link for the customer;
//   - drivers on shift get a login token for their phone (name and vehicle
//     inside); Dispatch Engine assigns them and tracks the delivery;
//   - the live map is Dispatch Engine's widget, embedded on the order page.
//
// Two front-ends use this server: the Customer UI (/api/...) and BiteRush's
// staff admin for restaurants and drivers (/api/admin/...). In a real
// product the admin API would sit behind staff login.
//
// No dependencies: Node 20+.
//
// Settings (environment variables):
//   PORT                   default 8095
//   DISPATCH_URL           Dispatch Engine API (default http://127.0.0.1:8080)
//   BITERUSH_SECRET_KEY   BiteRush's secret key; if unset, the server registers
//                          a sandbox app on first start and keeps its keys in .data/
//   SIMULATOR_URL          demo only: the simulator plays our on-shift drivers'
//                          phones (default http://127.0.0.1:8091; "" = off)

import http from "node:http";
import { randomUUID } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { Dispatch, DispatchError } from "./dispatch.mjs";
import { Store } from "./store.mjs";
import { ZONES, zoneById } from "./zones.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const dataDir = join(here, "..", ".data");
const PORT = Number(process.env.PORT ?? 8095);
const DISPATCH_URL = process.env.DISPATCH_URL ?? "http://127.0.0.1:8080";
const SIMULATOR_URL = process.env.SIMULATOR_URL ?? "http://127.0.0.1:8091";

mkdirSync(dataDir, { recursive: true });
const db = new Store(dataDir, JSON.parse(readFileSync(join(here, "restaurants.json"), "utf8")));

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// ---- Pricing (BiteRush's business, not Dispatch Engine's) --------------------

const DELIVERY_RADIUS_M = 7000;
const PLATFORM_FEE = 5;

function distanceM(a, b) {
  const R = 6371000, rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad, dLng = (b.lng - a.lng) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

const deliveryFee = (m) => 25 + Math.max(0, Math.ceil((m - 3000) / 1000)) * 8;

/** A restaurant's offer, applied automatically when the order qualifies. */
function discountFor(offer, itemTotal) {
  if (!offer || itemTotal < (offer.minOrder ?? 0)) return 0;
  if (offer.type === "percent") return Math.min(Math.round((itemTotal * offer.pct) / 100), offer.upTo ?? Infinity);
  if (offer.type === "flat") return Math.min(offer.amount, itemTotal);
  return 0;
}

// ---- Dispatch Engine connection ---------------------------------------------------

async function secretKey() {
  if (process.env.BITERUSH_SECRET_KEY) return process.env.BITERUSH_SECRET_KEY;
  const keysFile = join(dataDir, "keys.json");
  if (existsSync(keysFile)) return JSON.parse(readFileSync(keysFile, "utf8")).secretKey;
  const res = await new Dispatch({ baseUrl: DISPATCH_URL }).registerApp("BiteRush");
  writeFileSync(keysFile, JSON.stringify({ appId: res.app.id, ...res.keys }, null, 2));
  console.log(`registered BiteRush as ${res.app.id}; keys saved in examples/biterush/.data/keys.json`);
  return res.keys.secretKey;
}

let dispatch = null;
let key = null;

async function connect() {
  for (let attempt = 1; ; attempt++) {
    try {
      key = await secretKey();
      const d = new Dispatch({ baseUrl: DISPATCH_URL, secretKey: key });
      await d.listJobs(); // the key works and the engine is up
      console.log("connected to Dispatch Engine");
      return d;
    } catch (e) {
      if (attempt % 5 === 1) console.warn(`waiting for Dispatch Engine at ${DISPATCH_URL}: ${e.message}`);
      await sleep(2000);
    }
  }
}

// ---- Drivers on shift -> tokens -> their phones (the simulator, in the demo) ----

const tokens = new Map(); // driver id -> { token, expiresAt, name, vehicle }

/** Issue (or reuse) login tokens for every on-shift driver. A real driver
 *  app would fetch its own token from us at login; same call. */
async function shiftTokens() {
  const onShift = db.drivers.filter((d) => d.onShift);
  const stale = onShift.filter((d) => {
    const t = tokens.get(d.id);
    return !t || t.name !== d.name || t.vehicle !== d.vehicle || Date.parse(t.expiresAt) - Date.now() < 12 * 3600e3;
  });
  for (let i = 0; i < stale.length; i += 500) {
    const batch = stale.slice(i, i + 500);
    const res = await dispatch.driverTokens(batch);
    res.tokens.forEach((t, k) => tokens.set(t.agentId, { token: t.token, expiresAt: res.expiresAt, name: batch[k].name, vehicle: batch[k].vehicle }));
  }
  return onShift.map((d) => {
    const z = zoneById(d.zone);
    return { id: d.id, token: tokens.get(d.id).token, home: z ? { lat: z.lat, lng: z.lng } : undefined };
  });
}

let syncing = Promise.resolve();
/** Make exactly the on-shift drivers ride (serialised: one sync at a time). */
function syncShifts() {
  syncing = syncing.then(async () => {
    if (!SIMULATOR_URL || !dispatch) return;
    const drivers = await shiftTokens();
    const res = await fetch(`${SIMULATOR_URL}/fleet/drivers`, {
      method: "PUT",
      headers: { Authorization: `Bearer ${key}`, "Content-Type": "application/json" },
      body: JSON.stringify({ drivers }),
      signal: AbortSignal.timeout(10000),
    });
    if (!res.ok) throw new Error(`simulator: ${res.status} ${(await res.text()).trim()}`);
  });
  return syncing.catch((e) => {
    syncing = Promise.resolve();
    throw e;
  });
}

/** Keep the simulator in step (it may start later or restart). */
async function keepShiftsInSync() {
  let ok = false;
  for (;;) {
    try {
      await syncShifts();
      if (!ok) console.log(`${db.drivers.filter((d) => d.onShift).length} drivers on shift (simulated phones)`);
      ok = true;
    } catch (e) {
      if (ok || Math.random() < 0.2) console.warn("could not sync drivers on shift:", e.message);
      ok = false;
    }
    await sleep(ok ? 60_000 : 3000);
  }
}

// ---- HTTP helpers -------------------------------------------------------------------

class HttpError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

function send(res, status, body) {
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(body));
}

async function readJSON(req) {
  let raw = "";
  for await (const chunk of req) {
    raw += chunk;
    if (raw.length > 65_536) throw new HttpError(413, "body too large");
  }
  try {
    return JSON.parse(raw || "{}");
  } catch {
    throw new HttpError(400, "invalid JSON");
  }
}

const str = (v, max, field) => {
  const s = typeof v === "string" ? v.trim() : "";
  if (!s || s.length > max) throw new HttpError(422, `${field} is required (≤ ${max} characters)`);
  return s;
};
const slug = (s) => s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) || "item";
const uniqueId = (base, taken) => {
  let id = base;
  for (let n = 2; taken.has(id); n++) id = `${base}-${n}`;
  return id;
};

// Dish pictures the website can draw (see web/src/ui/DishArt.tsx).
const DISHES = ["thali", "biryani", "dosa", "pizza", "noodles", "momos", "kebab", "chaat", "bowl", "coffee"];

// ---- Customer UI API ------------------------------------------------------------------

function publicRestaurant(r, withMenu) {
  const { menu, open, ...rest } = r;
  const pureVeg = menu.length > 0 && menu.every((s) => s.items.every((i) => i.veg));
  return withMenu ? { ...rest, pureVeg, menu } : { ...rest, pureVeg, itemsCount: menu.reduce((n, s) => n + s.items.length, 0) };
}

async function orderView(o) {
  if (!o.trackingToken) {
    o.trackingToken = (await dispatch.createTrackingLink(o.jobId).catch(() => ({ token: null }))).token;
    if (o.trackingToken) db.save("orders");
  }
  let status = null;
  try {
    status = (await dispatch.getJob(o.jobId)).status;
  } catch (e) {
    if (!(e instanceof DispatchError && e.status === 404)) console.warn("dispatch lookup failed:", e.message);
  }
  const { jobId, ...order } = o;
  return { ...order, deliveryStatus: status };
}

async function placeOrder(body) {
  const r = db.restaurants.find((x) => x.id === body.restaurantId && x.open);
  if (!r) throw new HttpError(404, "restaurant not found or closed");
  const a = body.address;
  if (!a || typeof a.lat !== "number" || typeof a.lng !== "number") throw new HttpError(422, "choose a delivery address");
  const dist = distanceM(r.location, a);
  if (dist > DELIVERY_RADIUS_M) throw new HttpError(422, `${r.name} doesn't deliver that far (${(dist / 1000).toFixed(1)} km)`);

  const menu = new Map(r.menu.flatMap((s) => s.items).map((i) => [i.id, i]));
  const lines = [];
  for (const { id, qty } of body.items ?? []) {
    const item = menu.get(id);
    if (!item || !Number.isInteger(qty) || qty < 1 || qty > 20) throw new HttpError(422, "invalid cart");
    lines.push({ id, name: item.name, price: item.price, qty, veg: item.veg, photo: item.photo });
  }
  if (!lines.length) throw new HttpError(422, "your cart is empty");

  const itemTotal = lines.reduce((n, l) => n + l.price * l.qty, 0);
  const discount = discountFor(r.offer, itemTotal);
  const bill = {
    itemTotal,
    discount,
    offerCode: discount ? r.offer.code : undefined,
    deliveryFee: deliveryFee(dist),
    platformFee: PLATFORM_FEE,
    taxes: Math.round((itemTotal - discount) * 0.05), // GST on what the customer pays for food
  };
  bill.total = bill.itemTotal - bill.discount + bill.deliveryFee + bill.platformFee + bill.taxes;

  const id = "BR" + randomUUID().replaceAll("-", "").slice(0, 10).toUpperCase();
  // The integration: deliver from our restaurant to our customer...
  const job = await dispatch.createJob({
    pickup: { lat: r.location.lat, lng: r.location.lng, name: r.name, ref: r.id },
    drop: { lat: a.lat, lng: a.lng, name: a.label || "Customer", ref: id },
    orderId: id,
    searchTimeoutS: 8 * 60, // food: customers will wait a while for a partner
  });
  // ...and let the customer watch it. A job exists now: never lose the order
  // over the tracking link — fetch it again later if this fails.
  const link = await dispatch.createTrackingLink(job.id).catch(() => ({ token: null }));
  const order = {
    id,
    restaurant: { id: r.id, name: r.name, area: r.area, location: r.location, prepMin: r.prepMin, kind: r.art?.kind },
    lines,
    bill,
    address: { label: a.label ?? "", text: a.text ?? "", lat: a.lat, lng: a.lng },
    distanceM: Math.round(dist),
    jobId: job.id,
    trackingToken: link.token,
    placedAt: new Date().toISOString(),
  };
  db.orders.push(order);
  db.save("orders");
  return orderView(order);
}

// ---- Admin API: restaurants ----------------------------------------------------------

function addRestaurant(b) {
  const zone = zoneById(b.zone);
  if (!zone) throw new HttpError(422, "choose a zone");
  const name = str(b.name, 60, "name");
  const taken = new Set(db.restaurants.map((r) => r.id));
  if (b.dish !== undefined && !DISHES.includes(b.dish)) throw new HttpError(422, `dish must be one of ${DISHES.join(", ")}`);
  const jitter = () => (Math.random() - 0.5) * 0.008; // within ~400 m of the zone centre
  const r = {
    id: uniqueId(slug(name), taken),
    name,
    cuisine: str(b.cuisine, 60, "cuisine"),
    area: zone.name,
    zone: zone.id,
    address: (typeof b.address === "string" && b.address.trim()) || zone.name,
    location: { lat: +(zone.lat + jitter()).toFixed(6), lng: +(zone.lng + jitter()).toFixed(6) },
    rating: 4.2,
    priceForTwo: Math.max(100, Math.min(5000, Number(b.priceForTwo) || 400)),
    prepMin: Math.max(5, Math.min(60, Number(b.prepMin) || 12)),
    art: { kind: b.dish || "thali" },
    open: true,
    menu: [],
  };
  db.restaurants.push(r);
  db.save("restaurants");
  return r;
}

function restaurantOr404(id) {
  const r = db.restaurants.find((x) => x.id === id);
  if (!r) throw new HttpError(404, "restaurant not found");
  return r;
}

function addItem(r, b) {
  const section = str(b.section || "Menu", 40, "section");
  const name = str(b.name, 60, "name");
  const price = Number(b.price);
  if (!Number.isInteger(price) || price < 1 || price > 10000) throw new HttpError(422, "price must be a whole number of rupees");
  let sec = r.menu.find((s) => s.section === section);
  if (!sec) r.menu.push((sec = { section, items: [] }));
  const item = {
    id: uniqueId(slug(name), new Set(r.menu.flatMap((s) => s.items.map((i) => i.id)))),
    name,
    price,
    veg: b.veg !== false,
    desc: typeof b.desc === "string" ? b.desc.trim().slice(0, 120) : "",
  };
  sec.items.push(item);
  db.save("restaurants");
  return item;
}

// ---- Admin API: drivers -----------------------------------------------------------------

const VEHICLES = ["bike", "scooter", "bicycle", "car"];

function addDriver(b) {
  const zone = zoneById(b.zone);
  if (!zone) throw new HttpError(422, "choose a zone");
  if (!VEHICLES.includes(b.vehicle)) throw new HttpError(422, `vehicle must be one of ${VEHICLES.join(", ")}`);
  const n = db.drivers.reduce((m, d) => Math.max(m, Number(d.id.slice(2)) || 0), 0) + 1;
  const d = {
    id: `d-${String(n).padStart(3, "0")}`,
    name: str(b.name, 60, "name"),
    phone: typeof b.phone === "string" ? b.phone.trim().slice(0, 20) : "",
    vehicle: b.vehicle,
    zone: zone.id,
    onShift: b.onShift === true,
    createdAt: new Date().toISOString(),
  };
  db.drivers.push(d);
  db.save("drivers");
  return d;
}

/** Our drivers, with their live state from Dispatch Engine (online ones). */
async function driversWithStatus() {
  let live = [];
  try {
    live = (await dispatch.liveDrivers()).agents;
  } catch (e) {
    console.warn("live drivers unavailable:", e.message);
  }
  const byId = new Map(live.map((a) => [a.id, a]));
  return db.drivers.map((d) => ({ ...d, status: byId.get(d.id)?.status ?? "offline" }));
}

async function setShift(id, onShift) {
  const d = db.drivers.find((x) => x.id === id);
  if (!d) throw new HttpError(404, "driver not found");
  if (!onShift && d.onShift) {
    const { status } = await dispatch.driverStatus(id);
    if (status === "on_job" || status === "offered") {
      throw new HttpError(409, `${d.name} is on a delivery — end the shift after it is delivered`);
    }
  }
  d.onShift = onShift;
  db.save("drivers");
  await syncShifts().catch((e) => console.warn(e.message));
  return d;
}

// ---- Router -------------------------------------------------------------------------------

// Live ops: the engine hosts the map; we only hand our admin a fresh link.
let opsLink = null;
async function liveOpsLink() {
  if (!opsLink || Date.parse(opsLink.expiresAt) - Date.now() < 60 * 60 * 1000) opsLink = await dispatch.createOpsLink();
  return { url: opsLink.url, expiresAt: opsLink.expiresAt };
}

const routes = [
  ["GET", /^\/api\/admin\/live$/, () => liveOpsLink()],
  // Customer UI
  ["GET", /^\/api\/restaurants$/, () => ({ restaurants: db.restaurants.filter((r) => r.open).map((r) => publicRestaurant(r, false)) })],
  ["GET", /^\/api\/restaurants\/([\w-]+)$/, (m) => {
    const r = db.restaurants.find((x) => x.id === m[1] && x.open);
    if (!r) throw new HttpError(404, "restaurant not found or closed");
    return publicRestaurant(r, true);
  }],
  ["POST", /^\/api\/orders$/, async (_m, body) => [201, await placeOrder(body)]],
  ["GET", /^\/api\/orders\/(BR[A-Z0-9]+)$/, async (m) => orderView(orderOr404(m[1]))],
  ["POST", /^\/api\/orders\/(BR[A-Z0-9]+)\/cancel$/, async (m) => {
    const o = orderOr404(m[1]);
    await dispatch.cancelJob(o.jobId);
    o.cancelledAt = new Date().toISOString();
    db.save("orders");
    return orderView(o);
  }],

  // Admin: zones, restaurants, menus, drivers, orders
  ["GET", /^\/api\/admin\/zones$/, () => ({ zones: ZONES })],
  ["GET", /^\/api\/admin\/restaurants$/, () => ({ restaurants: db.restaurants })],
  ["POST", /^\/api\/admin\/restaurants$/, (_m, b) => [201, addRestaurant(b)]],
  ["PATCH", /^\/api\/admin\/restaurants\/([\w-]+)$/, (m, b) => {
    const r = restaurantOr404(m[1]);
    if (typeof b.open === "boolean") r.open = b.open;
    if (b.name !== undefined) r.name = str(b.name, 60, "name");
    if (b.cuisine !== undefined) r.cuisine = str(b.cuisine, 60, "cuisine");
    db.save("restaurants");
    return r;
  }],
  ["DELETE", /^\/api\/admin\/restaurants\/([\w-]+)$/, (m) => {
    restaurantOr404(m[1]);
    db.restaurants = db.restaurants.filter((r) => r.id !== m[1]);
    db.save("restaurants");
    return { deleted: m[1] };
  }],
  ["POST", /^\/api\/admin\/restaurants\/([\w-]+)\/items$/, (m, b) => [201, addItem(restaurantOr404(m[1]), b)]],
  ["DELETE", /^\/api\/admin\/restaurants\/([\w-]+)\/items\/([\w-]+)$/, (m) => {
    const r = restaurantOr404(m[1]);
    for (const s of r.menu) s.items = s.items.filter((i) => i.id !== m[2]);
    r.menu = r.menu.filter((s) => s.items.length);
    db.save("restaurants");
    return r;
  }],
  ["GET", /^\/api\/admin\/drivers$/, async () => ({ drivers: await driversWithStatus() })],
  ["POST", /^\/api\/admin\/drivers$/, async (_m, b) => {
    const d = addDriver(b);
    if (d.onShift) await syncShifts().catch((e) => console.warn(e.message));
    return [201, d];
  }],
  ["POST", /^\/api\/admin\/drivers\/(d-\d+)\/shift$/, async (m, b) => setShift(m[1], b.onShift === true)],
  ["DELETE", /^\/api\/admin\/drivers\/(d-\d+)$/, (m) => {
    const d = db.drivers.find((x) => x.id === m[1]);
    if (!d) throw new HttpError(404, "driver not found");
    if (d.onShift) throw new HttpError(409, "end the driver's shift first");
    db.drivers = db.drivers.filter((x) => x.id !== m[1]);
    db.save("drivers");
    return { deleted: m[1] };
  }],
  ["GET", /^\/api\/admin\/orders$/, async () => ({
    orders: await Promise.all([...db.orders].reverse().slice(0, 50).map(orderView)),
  })],
];

function orderOr404(id) {
  const o = db.orders.find((x) => x.id === id);
  if (!o) throw new HttpError(404, "order not found");
  return o;
}

const ready = connect().then((d) => {
  dispatch = d;
  void keepShiftsInSync();
});

http
  .createServer(async (req, res) => {
    const path = new URL(req.url, "http://localhost").pathname;
    try {
      const route = routes.find(([method, re]) => method === req.method && re.test(path));
      if (!route) return send(res, 404, { error: "not found" });
      if (!dispatch && !(await Promise.race([ready.then(() => true), sleep(3000).then(() => false)]))) {
        return send(res, 503, { error: "delivery service is starting; try again in a moment" });
      }
      const body = ["POST", "PATCH", "PUT"].includes(req.method) ? await readJSON(req) : {};
      const out = await route[2](path.match(route[1]), body);
      return Array.isArray(out) ? send(res, out[0], out[1]) : send(res, 200, out);
    } catch (e) {
      if (e instanceof HttpError) return send(res, e.status, { error: e.message });
      // The engine's own verdicts (422 bad address, 409 too late to cancel) go
      // to the customer as they are; its outages are ours to apologise for.
      if (e instanceof DispatchError) return send(res, e.status >= 400 && e.status < 500 && e.status !== 401 && e.status !== 429 ? e.status : 502, { error: e.message });
      console.error(e);
      send(res, 500, { error: "something went wrong" });
    }
  })
  .listen(PORT, "127.0.0.1", () => console.log(`BiteRush backend on http://127.0.0.1:${PORT}`));
