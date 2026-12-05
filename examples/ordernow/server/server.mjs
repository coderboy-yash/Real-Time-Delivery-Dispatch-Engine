// OrderNow — a fictional 10-minute grocery app (quick commerce), built on
// Dispatch Engine.
//
// The customer sees products and a delivery time, never a store. Behind the
// scenes OrderNow runs dark stores (small warehouses) across Bengaluru,
// each with its own stock and its own riders waiting outside. For every
// customer location OrderNow asks Dispatch Engine for quotes
// (POST /v1/quotes: how soon could each nearby store deliver here, with our
// riders, right now?) and serves the fastest store that has the goods.
// The order then becomes a normal delivery job from that store.
//
// OrderNow owns all of it — stores, stock, products, riders, orders.
// Dispatch Engine stores none of it.
//
// No dependencies: Node 20+.
//
// Settings: PORT (8096), DISPATCH_URL (http://127.0.0.1:8080),
// ORDERNOW_SECRET_KEY (else registers a sandbox app, keys in .data/),
// SIMULATOR_URL (http://127.0.0.1:8091; "" = no simulated riders).

import http from "node:http";
import { randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { Dispatch, DispatchError } from "./dispatch.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const dataDir = join(here, "..", ".data");
const PORT = Number(process.env.PORT ?? 8096);
const DISPATCH_URL = process.env.DISPATCH_URL ?? "http://127.0.0.1:8080";
const SIMULATOR_URL = process.env.SIMULATOR_URL ?? "http://127.0.0.1:8091";

const SERVE_RADIUS_M = 4000; // a dark store serves customers within 4 km
const PACK_S = 120; // picking and packing an order takes about two minutes
const RIDERS_PER_STORE = 3;

mkdirSync(dataDir, { recursive: true });
const catalog = JSON.parse(readFileSync(join(here, "catalog.json"), "utf8"));
const productById = new Map(catalog.products.map((p) => [p.id, p]));
const stores = JSON.parse(readFileSync(join(here, "stores.json"), "utf8"));

// ---- Our data (JSON files standing in for a database) -------------------------

function load(file, seed) {
  const path = join(dataDir, file);
  if (existsSync(path)) return JSON.parse(readFileSync(path, "utf8"));
  const data = seed();
  save(file, data);
  return data;
}
function save(file, data) {
  const path = join(dataDir, file);
  writeFileSync(path + ".tmp", JSON.stringify(data, null, 1));
  renameSync(path + ".tmp", path);
}

/** Stock per store: most items in stock, a few running low or out — every
 *  store a little different, as in real life. */
const stock = load("stock.json", () => {
  const out = {};
  stores.forEach((s, si) => {
    out[s.id] = {};
    catalog.products.forEach((p, pi) => {
      const r = (si * 31 + pi * 17) % 23;
      out[s.id][p.id] = r === 0 ? 0 : r < 3 ? 2 : 20 + r;
    });
  });
  return out;
});
const orders = load("orders.json", () => []);

const FIRST = ["Arjun", "Divya", "Naveen", "Ayesha", "Manoj", "Sneha", "Kiran", "Pooja", "Rahul", "Lakshmi", "Farhan", "Meena", "Suresh", "Kavya", "Imran", "Asha", "Vikram", "Nisha"];
/** Riders based at each dark store, waiting for the next order. */
const riders = load("riders.json", () =>
  stores.flatMap((s, si) =>
    Array.from({ length: RIDERS_PER_STORE }, (_, k) => {
      const n = si * RIDERS_PER_STORE + k;
      return { id: `on-r${String(n + 1).padStart(2, "0")}`, name: FIRST[n % FIRST.length], vehicle: n % 4 === 3 ? "bicycle" : "scooter", store: s.id };
    }),
  ),
);

// ---- Geometry, pricing ------------------------------------------------------------

function distanceM(a, b) {
  const R = 6371000, rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad, dLng = (b.lng - a.lng) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

const FREE_DELIVERY_ABOVE = 199;
const HANDLING = 4;
function billFor(lines) {
  const itemTotal = lines.reduce((n, l) => n + l.price * l.qty, 0);
  const mrpTotal = lines.reduce((n, l) => n + l.mrp * l.qty, 0);
  const deliveryFee = itemTotal >= FREE_DELIVERY_ABOVE ? 0 : 25;
  return { itemTotal, mrpTotal, saved: mrpTotal - itemTotal, deliveryFee, handling: HANDLING, total: itemTotal + deliveryFee + HANDLING, freeDeliveryAbove: FREE_DELIVERY_ABOVE };
}

// ---- Dispatch Engine ----------------------------------------------------------------

let dispatch = null;
let key = null;

async function connect() {
  for (let attempt = 1; ; attempt++) {
    try {
      if (process.env.ORDERNOW_SECRET_KEY) key = process.env.ORDERNOW_SECRET_KEY;
      else if (existsSync(join(dataDir, "keys.json"))) key = JSON.parse(readFileSync(join(dataDir, "keys.json"), "utf8")).secretKey;
      else {
        const res = await new Dispatch({ baseUrl: DISPATCH_URL }).registerApp("OrderNow");
        save("keys.json", { appId: res.app.id, ...res.keys });
        key = res.keys.secretKey;
        console.log(`registered OrderNow as ${res.app.id}; keys in examples/ordernow/.data/keys.json`);
      }
      const d = new Dispatch({ baseUrl: DISPATCH_URL, secretKey: key });
      await d.listJobs();
      console.log("connected to Dispatch Engine");
      return d;
    } catch (e) {
      if (attempt % 5 === 1) console.warn(`waiting for Dispatch Engine at ${DISPATCH_URL}: ${e.message}`);
      await new Promise((r) => setTimeout(r, 2000));
    }
  }
}

/** Demo only: the simulator plays our riders' phones, each waiting at its
 *  store. A real rider app would fetch its token from us at login. */
async function keepRidersOnShift() {
  let ok = false;
  for (;;) {
    try {
      const res = await dispatch.driverTokens(riders, 72);
      const home = Object.fromEntries(stores.map((s) => [s.id, s.location]));
      const body = { drivers: res.tokens.map((t, i) => ({ id: t.agentId, token: t.token, home: home[riders[i].store] })) };
      const r = await fetch(`${SIMULATOR_URL}/fleet/drivers`, {
        method: "PUT",
        headers: { Authorization: `Bearer ${key}`, "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (!r.ok) throw new Error(`simulator ${r.status}: ${(await r.text()).trim()}`);
      if (!ok) console.log(`${riders.length} riders on shift at ${stores.length} dark stores (simulated phones)`);
      ok = true;
    } catch (e) {
      if (ok) console.warn("could not sync riders:", e.message);
      ok = false;
    }
    await new Promise((r) => setTimeout(r, ok ? 30 * 60_000 : 3000)); // tokens last 72 h
  }
}

// ---- Which dark store serves this customer? -------------------------------------

const quoteCache = new Map(); // "lat,lng" -> { at, ranked }

/** Stores that can reach the customer, fastest first, with delivery minutes.
 *  The promise = fastest rider to the store or packing, whichever is longer,
 *  plus the ride to the customer. */
async function rankStores(drop) {
  const k = `${drop.lat.toFixed(4)},${drop.lng.toFixed(4)}`;
  const hit = quoteCache.get(k);
  if (hit && Date.now() - hit.at < 15_000) return hit.ranked;
  const nearby = stores.filter((s) => distanceM(s.location, drop) <= SERVE_RADIUS_M);
  if (!nearby.length) return [];
  let quotes = [];
  try {
    quotes = await dispatch.quotes(drop, nearby.map((s) => ({ ...s.location, ref: s.id })));
  } catch (e) {
    console.warn("quotes failed, falling back to distance:", e.message);
  }
  const byRef = new Map(quotes.map((q) => [q.ref, q]));
  const ranked = nearby
    .map((s) => {
      const q = byRef.get(s.id);
      const tripS = q?.tripS ?? (distanceM(s.location, drop) * 1.35) / 6;
      const riderS = q?.deliverable ? q.pickupEtaS : null;
      const etaS = Math.max(PACK_S, riderS ?? PACK_S * 2) + tripS;
      return { store: s, deliverable: q ? q.deliverable : true, etaMin: Math.max(6, Math.ceil(etaS / 60)), riders: q?.ridersNearby ?? 0 };
    })
    .sort((a, b) => Number(b.deliverable) - Number(a.deliverable) || a.etaMin - b.etaMin);
  quoteCache.set(k, { at: Date.now(), ranked });
  return ranked;
}

// ---- HTTP -----------------------------------------------------------------------------

class HttpError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}
const send = (res, status, body) => {
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(body));
};
async function readJSON(req) {
  let raw = "";
  for await (const c of req) {
    raw += c;
    if (raw.length > 65536) throw new HttpError(413, "body too large");
  }
  try {
    return JSON.parse(raw || "{}");
  } catch {
    throw new HttpError(400, "invalid JSON");
  }
}
const point = (url) => {
  const lat = Number(url.searchParams.get("lat")), lng = Number(url.searchParams.get("lng"));
  if (!Number.isFinite(lat) || !Number.isFinite(lng)) throw new HttpError(422, "lat and lng are required");
  return { lat, lng };
};

/** What the customer sees for an address: products, stock, one delivery time. */
async function catalogFor(drop) {
  const ranked = await rankStores(drop);
  const best = ranked[0];
  const s = best ? stock[best.store.id] : {};
  return {
    serviceable: !!best,
    etaMin: best?.etaMin ?? null,
    busy: best ? !best.deliverable : false,
    categories: catalog.categories,
    products: catalog.products.map(({ q, ...p }) => ({ ...p, photo: `/photos/${p.id}.jpg`, inStock: best ? (s[p.id] ?? 0) > 0 : false, left: best && s[p.id] > 0 && s[p.id] <= 3 ? s[p.id] : undefined })),
  };
}

async function placeOrder(body) {
  const a = body.address;
  if (!a || typeof a.lat !== "number" || typeof a.lng !== "number") throw new HttpError(422, "choose a delivery address");
  const want = (body.items ?? []).filter((i) => productById.has(i.id) && Number.isInteger(i.qty) && i.qty > 0 && i.qty <= 20);
  if (!want.length) throw new HttpError(422, "your cart is empty");

  // Fastest store that has everything; if none has it all, say what's missing at the fastest.
  const ranked = await rankStores(a);
  if (!ranked.length) throw new HttpError(422, "Sorry — we don't deliver to this address yet");
  const full = ranked.find((r) => r.deliverable && want.every((i) => (stock[r.store.id][i.id] ?? 0) >= i.qty));
  if (!full) {
    const s = stock[ranked[0].store.id];
    const missing = want.filter((i) => (s[i.id] ?? 0) < i.qty).map((i) => productById.get(i.id).name);
    throw new HttpError(409, missing.length ? `Just sold out: ${missing.join(", ")}` : "All our riders nearby are busy — try again in a minute");
  }
  const store = full.store;
  for (const i of want) stock[store.id][i.id] -= i.qty;
  save("stock.json", stock);

  const lines = want.map((i) => {
    const p = productById.get(i.id);
    return { id: p.id, name: p.name, unit: p.unit, price: p.price, mrp: p.mrp, qty: i.qty, photo: `/photos/${p.id}.jpg` };
  });
  const id = "ON" + randomUUID().replaceAll("-", "").slice(0, 10).toUpperCase();
  // Deliver from the chosen dark store; the customer sees "OrderNow", not the store.
  let job;
  try {
    job = await dispatch.createJob({
      pickup: { lat: store.location.lat, lng: store.location.lng, name: `${store.area} store`, ref: store.id },
      drop: { lat: a.lat, lng: a.lng, name: a.label || "Customer", ref: id },
      orderId: id,
      searchTimeoutS: 3 * 60, // 10-minute groceries: no point waiting longer
    });
  } catch (e) {
    for (const i of want) stock[store.id][i.id] += i.qty; // no delivery, no sale: back on the shelf
    save("stock.json", stock);
    throw e;
  }
  const link = await dispatch.createTrackingLink(job.id).catch(() => ({ token: null })); // fetched again later if it failed
  const order = { id, lines, bill: billFor(lines), etaMin: full.etaMin, address: { label: a.label ?? "", text: a.text ?? "" }, store: store.id, jobId: job.id, trackingToken: link.token, placedAt: new Date().toISOString() };
  orders.push(order);
  save("orders.json", orders);
  quoteCache.clear();
  return view(order);
}

/** No rider was free in time (engine: UNASSIGNED): the order is off — put
 *  the items back on the shelf, once. */
function noRider(o) {
  if (o.noRiderAt || o.cancelledAt) return;
  for (const l of o.lines) stock[o.store][l.id] += l.qty;
  o.noRiderAt = new Date().toISOString();
  save("stock.json", stock);
  save("orders.json", orders);
  console.log(`order ${o.id}: no rider in time; stock restored`);
}

// Without webhooks we learn an order's fate by asking: check open orders
// every 30 s so stock comes back even if the customer closed the page.
setInterval(async () => {
  if (!dispatch) return;
  const open = orders.filter((o) => !o.cancelledAt && !o.noRiderAt && !o.deliveredAt && Date.now() - Date.parse(o.placedAt) < 3600e3);
  for (const o of open) {
    try {
      const st = (await dispatch.getJob(o.jobId)).status;
      if (st === "UNASSIGNED") noRider(o);
      else if (st === "DELIVERED") {
        o.deliveredAt = new Date().toISOString();
        save("orders.json", orders);
      }
    } catch {
      /* next round */
    }
  }
}, 30_000).unref();

async function view(o) {
  if (!o.trackingToken) {
    o.trackingToken = (await dispatch.createTrackingLink(o.jobId).catch(() => ({ token: null }))).token;
    if (o.trackingToken) save("orders.json", orders);
  }
  let status = null;
  try {
    status = (await dispatch.getJob(o.jobId)).status;
  } catch {
    /* engine unavailable: show what we know */
  }
  if (status === "UNASSIGNED") noRider(o);
  const { jobId, store, ...rest } = o; // the store stays internal
  return { ...rest, deliveryStatus: status };
}

// Live ops: the engine hosts the map; we only hand our admin a fresh link.
let opsLink = null;
async function liveOpsLink() {
  if (!opsLink || Date.parse(opsLink.expiresAt) - Date.now() < 60 * 60 * 1000) opsLink = await dispatch.createOpsLink();
  return { url: opsLink.url, expiresAt: opsLink.expiresAt };
}

const routes = [
  ["GET", /^\/api\/admin\/live$/, () => liveOpsLink()],
  ["GET", /^\/api\/catalog$/, async (_m, _b, url) => catalogFor(point(url))],
  ["POST", /^\/api\/orders$/, async (_m, b) => [201, await placeOrder(b)]],
  ["GET", /^\/api\/orders\/(ON[A-Z0-9]+)$/, async (m) => view(orderOr404(m[1]))],
  ["POST", /^\/api\/orders\/(ON[A-Z0-9]+)\/cancel$/, async (m) => {
    const o = orderOr404(m[1]);
    await dispatch.cancelJob(o.jobId);
    if (!o.cancelledAt && !o.noRiderAt) for (const l of o.lines) stock[o.store][l.id] += l.qty; // back on the shelf
    o.cancelledAt = new Date().toISOString();
    save("stock.json", stock);
    save("orders.json", orders);
    return view(o);
  }],
];
function orderOr404(id) {
  const o = orders.find((x) => x.id === id);
  if (!o) throw new HttpError(404, "order not found");
  return o;
}

const ready = connect().then((d) => {
  dispatch = d;
  if (SIMULATOR_URL) void keepRidersOnShift();
});

http
  .createServer(async (req, res) => {
    const url = new URL(req.url, "http://localhost");
    try {
      const route = routes.find(([m, re]) => m === req.method && re.test(url.pathname));
      if (!route) return send(res, 404, { error: "not found" });
      if (!dispatch && !(await Promise.race([ready.then(() => true), new Promise((r) => setTimeout(() => r(false), 3000))])))
        return send(res, 503, { error: "starting up; try again in a moment" });
      const body = req.method === "POST" ? await readJSON(req) : {};
      const out = await route[2](url.pathname.match(route[1]), body, url);
      return Array.isArray(out) ? send(res, out[0], out[1]) : send(res, 200, out);
    } catch (e) {
      if (e instanceof HttpError) return send(res, e.status, { error: e.message });
      if (e instanceof DispatchError) return send(res, e.status >= 400 && e.status < 500 && e.status !== 401 && e.status !== 429 ? e.status : 502, { error: e.message });
      console.error(e);
      send(res, 500, { error: "something went wrong" });
    }
  })
  .listen(PORT, "127.0.0.1", () => console.log(`OrderNow backend on http://127.0.0.1:${PORT}`));
