import { useEffect, useMemo, useRef, useState } from "react";
import { LngLatBounds, Map as MapLibreMap, NavigationControl, Popup, type GeoJSONSource } from "maplibre-gl";
import "../map/setup";
import type { Feature, FeatureCollection } from "geojson";
import { BENGALURU_BOUNDS, BENGALURU_CENTER, cityStyle } from "../map/style";

type Point = { lat: number; lng: number };
type Stage = "searching" | "to_pickup" | "at_pickup" | "to_drop";
type Rider = { id: string; status: "available" | "offered" | "on_job" | "offline" | "blocked"; name?: string; vehicle?: string; position?: Point };
type Order = {
  id: string;
  stage: Stage;
  pickup: { name?: string; location: Point };
  drop: { name?: string; location: Point };
  ref?: string;
  agentId?: string;
  pickupEtaS?: number;
  createdAt: string;
  stageSince: string;
  alert?: Alert;
  alertS?: number;
};
type Alert = "no_rider" | "late_to_pickup" | "long_wait_pickup" | "late_to_customer";
type Counts = { ridersFree: number; ridersBusy: number; needsAttention: number; findingRider: number; onTheWay: number; deliveredLastHour: number; failedLastHour: number };
type Ops = { riders: Rider[]; orders: Order[]; counts: Counts; expiresAt: string; conditions: "normal" | "rain" | "heavy_rain" };

const POLL_MS = 3000;
const ALERT_TEXT: Record<Alert, (min: number) => string> = {
  no_rider: (m) => `No rider for ${m} min`,
  late_to_pickup: (m) => `${m} min late to pickup`,
  long_wait_pickup: (m) => `Waiting at pickup ${m} min — order ready?`,
  late_to_customer: (m) => `${m} min late to customer`,
};
const FILTERS: { id: "all" | "attention" | Stage; label: string }[] = [
  { id: "all", label: "All" },
  { id: "attention", label: "Needs attention" },
  { id: "searching", label: "Finding rider" },
  { id: "to_pickup", label: "To pickup" },
  { id: "at_pickup", label: "At pickup" },
  { id: "to_drop", label: "To customer" },
];

const STAGE: Record<Stage, { label: string; tone: string }> = {
  searching: { label: "Finding rider", tone: "bg-amber-100 text-amber-800" },
  to_pickup: { label: "To pickup", tone: "bg-sky-100 text-sky-800" },
  at_pickup: { label: "At pickup", tone: "bg-violet-100 text-violet-800" },
  to_drop: { label: "To customer", tone: "bg-emerald-100 text-emerald-800" },
};
const RIDER_COLOR = { available: "#16a34a", offered: "#f59e0b", on_job: "#2563eb" };

function readParams() {
  const token = decodeURIComponent(window.location.hash.replace(/^#/, ""));
  const q = new URLSearchParams(window.location.search);
  const accent = /^[0-9a-fA-F]{6}$/.test(q.get("accent") ?? "") ? `#${q.get("accent")}` : "#dc2626";
  return { token, accent };
}

/** Dispatch Engine's hosted live ops map: all of one platform's riders and
 *  live orders. Platforms embed it in their admin with a link their server
 *  gets from POST /v1/ops/link — no map code and no API key in the browser. */
export function OpsPage() {
  const { token, accent } = useMemo(readParams, []);
  const [data, setData] = useState<Ops | null>(null);
  const [error, setError] = useState<string | null>(token ? null : "No ops link.");
  const [selected, setSelected] = useState<string | null>(null);
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["id"]>("all");
  const [query, setQuery] = useState("");
  const [now, setNow] = useState(Date.now());

  useEffect(() => {
    if (!token) return;
    let stop = false;
    let timer = 0;
    const poll = async () => {
      try {
        const res = await fetch(`/v1/ops/${encodeURIComponent(token)}`);
        const body = await res.json();
        if (!res.ok) {
          setError(res.status === 410 ? "This ops link has expired: reopen Live ops from your admin." : (body.error ?? "Live ops unavailable."));
          if (res.status === 410 || res.status === 404) return; // won't fix itself
        } else {
          setData(body);
          setError(null);
        }
      } catch {
        // network blip: keep the last board, retry
      }
      if (!stop) timer = window.setTimeout(poll, POLL_MS);
    };
    void poll();
    const tick = window.setInterval(() => setNow(Date.now()), 1000);
    return () => {
      stop = true;
      window.clearTimeout(timer);
      window.clearInterval(tick);
    };
  }, [token]);

  const riders = new Map((data?.riders ?? []).map((r) => [r.id, r]));
  const attention = data?.counts.needsAttention ?? 0;
  // The tab says how many orders need someone, even when it's in the background.
  useEffect(() => {
    document.title = attention > 0 ? `(${attention}) Live ops` : "Live ops";
  }, [attention]);
  const q = query.trim().toLowerCase();
  const orders = (data?.orders ?? []).filter((o) => {
    if (filter === "attention" ? !o.alert : filter !== "all" && o.stage !== filter) return false;
    if (!q) return true;
    const r = o.agentId ? riders.get(o.agentId) : undefined;
    return [o.ref, o.id, o.pickup.name, o.drop.name, o.agentId, r?.name].some((x) => x?.toLowerCase().includes(q));
  });
  const countOf = (id: (typeof FILTERS)[number]["id"]) =>
    id === "all" ? (data?.orders.length ?? 0) : id === "attention" ? attention : (data?.orders.filter((o) => o.stage === id).length ?? 0);
  const c = data?.counts;

  return (
    <div className="flex h-full bg-white font-sans text-neutral-900">
      <div className="relative min-w-0 flex-1">
        <OpsMap data={data} accent={accent} selected={selected} onSelect={setSelected} />
        {error && <div className="absolute top-3 left-1/2 -translate-x-1/2 rounded-lg bg-neutral-900 px-3 py-2 text-[13px] text-white">{error}</div>}
        {data && data.conditions !== "normal" && !error && (
          <div className="absolute top-3 left-3 rounded-lg bg-sky-600 px-3 py-2 text-[13px] font-medium text-white shadow">
            {data.conditions === "heavy_rain" ? "Heavy rain" : "Rain"}: ETAs and time limits are stretched (×{data.conditions === "heavy_rain" ? "1.6" : "1.3"}). Expect fewer free riders.
          </div>
        )}
        <Legend />
      </div>
      <aside className="flex w-[340px] shrink-0 flex-col border-l border-neutral-200">
        <div className="grid grid-cols-3 gap-px border-b border-neutral-200 bg-neutral-200 text-center">
          <Stat label="Free riders" value={c?.ridersFree} />
          <Stat label="Busy riders" value={c?.ridersBusy} />
          <Stat label="Finding rider" value={c?.findingRider} warn={!!c && c.findingRider > 0 && c.ridersFree === 0} />
          <Stat label="On the way" value={c?.onTheWay} />
          <Stat label="Delivered · 1 h" value={c?.deliveredLastHour} />
          <Stat label="Failed · 1 h" value={c?.failedLastHour} warn={!!c && c.failedLastHour > 0} />
        </div>
        <div className="space-y-2 px-3 pt-3 pb-2">
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search order no., store, customer or rider"
            className="w-full rounded-lg border border-neutral-200 px-3 py-1.5 text-[13px] outline-none focus:border-neutral-400"
          />
          <div className="flex flex-wrap gap-1">
            {FILTERS.map((f) => {
              const n = countOf(f.id);
              const on = filter === f.id;
              const alarm = f.id === "attention" && n > 0;
              return (
                <button
                  key={f.id}
                  onClick={() => setFilter(f.id)}
                  className={`rounded-full border px-2 py-0.5 text-[11.5px] font-medium ${
                    on ? "border-neutral-900 bg-neutral-900 text-white" : alarm ? "border-red-300 bg-red-50 text-red-700" : "border-neutral-200 text-neutral-600 hover:bg-neutral-50"
                  }`}
                >
                  {f.label} {n}
                </button>
              );
            })}
          </div>
        </div>
        <ol className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
          {orders.map((o) => {
            const age = Math.max(0, Math.round((now - Date.parse(o.createdAt)) / 1000));
            const rider = o.agentId ? riders.get(o.agentId) : undefined;
            const slow = !!o.alert;
            return (
              <li key={o.id}>
                <button
                  onClick={() => setSelected(o.id === selected ? null : o.id)}
                  className={`w-full rounded-lg border-l-[3px] px-2.5 py-2 text-left text-[13px] hover:bg-neutral-50 ${o.alert ? "border-red-500" : "border-transparent"} ${o.id === selected ? "bg-neutral-100" : ""}`}
                >
                  <div className="flex items-center gap-2">
                    <span className={`rounded px-1.5 py-0.5 text-[11px] font-medium ${STAGE[o.stage].tone}`}>{STAGE[o.stage].label}</span>
                    <span className="truncate font-mono text-[11px] text-neutral-500">{o.ref ?? o.id.slice(-6)}</span>
                    <span className={`ml-auto font-mono text-[11px] ${slow ? "font-semibold text-red-600" : "text-neutral-500"}`}>{mmss(age)}</span>
                  </div>
                  <div className="mt-1 truncate">
                    {o.pickup.name ?? "Pickup"} <span className="text-neutral-400">→</span> {o.drop.name ?? "Customer"}
                  </div>
                  <div className="mt-0.5 text-[12px] text-neutral-500">
                    {rider ? `${rider.name ?? rider.id} · ${rider.vehicle ?? "rider"}` : o.agentId ? o.agentId : "Looking for a rider…"}
                  </div>
                  {o.alert && (
                    <div className="mt-1 text-[12px] font-semibold text-red-600">{ALERT_TEXT[o.alert](Math.max(1, Math.round((o.alertS ?? 0) / 60)))}</div>
                  )}
                </button>
              </li>
            );
          })}
          {data && orders.length === 0 && (
            <li className="px-2.5 py-6 text-center text-[13px] text-neutral-500">
              {data.orders.length === 0 ? "No live orders right now." : filter === "attention" && !q ? "Nothing needs attention." : "No orders match."}
            </li>
          )}
        </ol>
        <div className="border-t border-neutral-200 px-4 py-2 text-[11px] text-neutral-400">
          Live from Dispatch Engine · updates every {POLL_MS / 1000} s
        </div>
      </aside>
    </div>
  );
}

function Stat(props: { label: string; value?: number; warn?: boolean }) {
  return (
    <div className="bg-white px-2 py-2.5">
      <div className={`text-xl leading-none font-bold tabular-nums ${props.warn ? "text-red-600" : ""}`}>{props.value ?? "–"}</div>
      <div className="mt-1 text-[11px] text-neutral-500">{props.label}</div>
    </div>
  );
}

function Legend() {
  const item = (color: string, label: string, square = false) => (
    <span className="flex items-center gap-1.5">
      <span className={`inline-block h-2.5 w-2.5 ${square ? "rounded-sm border-2 border-neutral-900 bg-white" : "rounded-full"}`} style={square ? {} : { background: color }} />
      {label}
    </span>
  );
  return (
    <div className="absolute bottom-3 left-3 flex flex-wrap gap-3 rounded-lg bg-white/95 px-3 py-2 text-[12px] text-neutral-700 shadow">
      {item(RIDER_COLOR.available, "Free rider")}
      {item(RIDER_COLOR.offered, "Offered")}
      {item(RIDER_COLOR.on_job, "On a delivery")}
      {item("", "Pickup", true)}
      {item("#171717", "Customer")}
    </div>
  );
}

function mmss(s: number): string {
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** The board's map: riders by state, each live order's pickup and customer,
 *  and a line from its rider to where they are heading. */
function OpsMap(props: { data: Ops | null; accent: string; selected: string | null; onSelect: (id: string | null) => void }) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const ready = useRef(false);
  const latest = useRef(props);
  latest.current = props;
  const framed = useRef(false);

  useEffect(() => {
    if (!container.current) return;
    const map = new MapLibreMap({
      container: container.current,
      style: cityStyle("light"),
      center: BENGALURU_CENTER,
      zoom: 11,
      maxBounds: BENGALURU_BOUNDS,
      attributionControl: { compact: true },
    });
    map.addControl(new NavigationControl({ showCompass: false }), "top-right");
    map.on("load", () => {
      for (const id of ["links", "stops", "riders"]) map.addSource(id, { type: "geojson", data: empty });
      map.addLayer({
        id: "links",
        type: "line",
        source: "links",
        paint: {
          "line-color": ["case", ["get", "selected"], props.accent, "#64748b"],
          "line-width": ["case", ["get", "selected"], 3, 1.5],
          "line-dasharray": [2, 1.5],
          "line-opacity": ["case", ["get", "dim"], 0.25, 0.9],
        },
      });
      map.addLayer({
        id: "stops",
        type: "circle",
        source: "stops",
        paint: {
          "circle-radius": ["case", ["get", "selected"], 8, 5.5],
          "circle-color": ["case", ["==", ["get", "kind"], "pickup"], "#ffffff", "#171717"],
          "circle-stroke-color": ["case", ["==", ["get", "alert"], true], "#dc2626", ["==", ["get", "kind"], "pickup"], "#171717", "#ffffff"],
          "circle-stroke-width": 2.5,
          "circle-opacity": ["case", ["get", "dim"], 0.3, 1],
          "circle-stroke-opacity": ["case", ["get", "dim"], 0.3, 1],
        },
      });
      map.addLayer({
        id: "riders",
        type: "circle",
        source: "riders",
        paint: {
          "circle-radius": ["interpolate", ["linear"], ["zoom"], 10, 4, 14, 8],
          "circle-color": ["match", ["get", "status"], "available", RIDER_COLOR.available, "offered", RIDER_COLOR.offered, RIDER_COLOR.on_job],
          "circle-stroke-color": "#ffffff",
          "circle-stroke-width": 2,
        },
      });
      map.addLayer({
        id: "rider-names",
        type: "symbol",
        source: "riders",
        minzoom: 13,
        layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Medium"], "text-size": 11, "text-offset": [0, 1.2], "text-anchor": "top" },
        paint: { "text-color": "#171717", "text-halo-color": "#ffffff", "text-halo-width": 1.5 },
      });
      ready.current = true;
      draw(map, latest.current);
    });
    // Click an order's pickup or customer to select it; a rider for details.
    map.on("click", "stops", (e) => {
      const id = e.features?.[0]?.properties?.order as string | undefined;
      if (id) latest.current.onSelect(id);
    });
    map.on("click", "riders", (e) => {
      const p = e.features?.[0]?.properties;
      if (!p) return;
      new Popup({ closeButton: false, offset: 10 })
        .setLngLat(e.lngLat)
        .setHTML(`<b>${escape(p.name || p.id)}</b><br/><span style="color:#525252">${escape(p.vehicle || "rider")} · ${escape(p.label)}</span>`)
        .addTo(map);
    });
    for (const layer of ["stops", "riders"]) {
      map.on("mouseenter", layer, () => (map.getCanvas().style.cursor = "pointer"));
      map.on("mouseleave", layer, () => (map.getCanvas().style.cursor = ""));
    }
    mapRef.current = map;
    return () => {
      ready.current = false;
      map.remove();
    };
  }, [props.accent]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready.current) return;
    draw(map, props);
    const d = props.data;
    // Frame the fleet once, then leave the view to the user; fly to a
    // selected order.
    if (d && !framed.current && d.riders.some((r) => r.position)) {
      framed.current = true;
      const b = new LngLatBounds();
      for (const r of d.riders) if (r.position) b.extend([r.position.lng, r.position.lat]);
      for (const o of d.orders) b.extend([o.drop.location.lng, o.drop.location.lat]);
      map.fitBounds(b, { padding: 60, maxZoom: 14, duration: 0 });
    }
  }, [props]);

  useEffect(() => {
    const map = mapRef.current;
    const o = props.data?.orders.find((x) => x.id === props.selected);
    if (!map || !o) return;
    const b = new LngLatBounds([o.pickup.location.lng, o.pickup.location.lat], [o.pickup.location.lng, o.pickup.location.lat]);
    b.extend([o.drop.location.lng, o.drop.location.lat]);
    const r = o.agentId ? props.data?.riders.find((x) => x.id === o.agentId) : undefined;
    if (r?.position) b.extend([r.position.lng, r.position.lat]);
    map.fitBounds(b, { padding: 90, maxZoom: 15, duration: 600 });
  }, [props.selected]);

  // MapLibre styles its container position: relative, so the absolute
  // fill goes on a wrapper.
  return (
    <div className="absolute inset-0">
      <div ref={container} className="h-full w-full" />
    </div>
  );
}

const empty: FeatureCollection = { type: "FeatureCollection", features: [] };

const STATUS_LABEL: Record<string, string> = { available: "free", offered: "offered a job", on_job: "on a delivery" };

function draw(map: MapLibreMap, p: { data: Ops | null; selected: string | null }) {
  const d = p.data;
  if (!d) return;
  const pos = new Map(d.riders.filter((r) => r.position).map((r) => [r.id, r.position!]));
  const stops: Feature[] = [];
  const links: Feature[] = [];
  for (const o of d.orders) {
    const selected = o.id === p.selected;
    const dim = p.selected != null && !selected;
    stops.push(pt(o.pickup.location, { kind: "pickup", order: o.id, selected, dim, alert: !!o.alert }));
    stops.push(pt(o.drop.location, { kind: "drop", order: o.id, selected, dim, alert: !!o.alert }));
    const from = o.agentId ? pos.get(o.agentId) : undefined;
    const to = o.stage === "to_drop" ? o.drop.location : o.pickup.location;
    if (from) links.push(line([from, to], { selected, dim }));
    if (o.stage === "to_pickup" || o.stage === "at_pickup" || o.stage === "searching") {
      links.push(line([o.pickup.location, o.drop.location], { selected, dim: dim || !selected }));
    }
  }
  const riders = d.riders
    .filter((r) => r.position && r.status in RIDER_COLOR)
    .map((r) => pt(r.position!, { id: r.id, name: r.name ?? r.id, vehicle: r.vehicle ?? "", status: r.status, label: STATUS_LABEL[r.status] ?? r.status }));
  (map.getSource("stops") as GeoJSONSource | undefined)?.setData({ type: "FeatureCollection", features: stops });
  (map.getSource("links") as GeoJSONSource | undefined)?.setData({ type: "FeatureCollection", features: links });
  (map.getSource("riders") as GeoJSONSource | undefined)?.setData({ type: "FeatureCollection", features: riders });
}

function pt(p: Point, properties: Record<string, unknown>): Feature {
  return { type: "Feature", properties, geometry: { type: "Point", coordinates: [p.lng, p.lat] } };
}

function line(ps: Point[], properties: Record<string, unknown>): Feature {
  return { type: "Feature", properties, geometry: { type: "LineString", coordinates: ps.map((p) => [p.lng, p.lat]) } };
}

function escape(s: string): string {
  return s.replace(/[&<>"']/g, (ch) => `&#${ch.charCodeAt(0)};`);
}
