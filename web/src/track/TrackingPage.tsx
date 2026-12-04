import { useEffect, useMemo, useRef, useState } from "react";
import { LngLatBounds, Map as MapLibreMap, type GeoJSONSource } from "maplibre-gl";
import "../map/setup";
import type { FeatureCollection } from "geojson";
import { BENGALURU_BOUNDS, cityStyle } from "../map/style";
import { decodePolyline } from "../lib/polyline";

type Point = { lat: number; lng: number };
type Stage = "searching" | "to_pickup" | "at_pickup" | "to_drop" | "delivered" | "cancelled" | "unassigned";
type Tracking = {
  stage: Stage;
  pickup: { name?: string; location: Point };
  drop: { location: Point };
  route?: { polyline: string; distanceM: number; durationS: number };
  rider?: { firstName: string; vehicle: string; position?: Point };
  leg?: { to: "pickup" | "drop"; polyline: string; durationS: number; distanceM: number };
  etaS?: number;
  timeline: { stage: Stage; at: string }[];
};

const FINAL: Stage[] = ["delivered", "cancelled", "unassigned"];
const POLL_MS = 2500;

function readParams() {
  const token = decodeURIComponent(window.location.hash.replace(/^#/, ""));
  const q = new URLSearchParams(window.location.search);
  const accent = /^[0-9a-fA-F]{6}$/.test(q.get("accent") ?? "") ? `#${q.get("accent")}` : "#dc2626";
  return { token, accent };
}

/** Dispatch Engine's hosted tracking page: one delivery, live. Platforms
 *  embed it (<dispatch-tracking token="…">) instead of building a map. */
export function TrackingPage() {
  const { token, accent } = useMemo(readParams, []);
  const [data, setData] = useState<Tracking | null>(null);
  const [error, setError] = useState<string | null>(token ? null : "No tracking link.");

  useEffect(() => {
    if (!token) return;
    let stop = false;
    let timer = 0;
    const poll = async () => {
      try {
        const res = await fetch(`/v1/tracking/${encodeURIComponent(token)}`);
        const body = await res.json();
        if (!res.ok) {
          setError(res.status === 410 ? "This tracking link has expired." : (body.error ?? "Tracking unavailable."));
          return; // a bad or expired link won't fix itself
        }
        setData(body);
        setError(null);
        if (FINAL.includes(body.stage)) return;
      } catch {
        setError(null); // network blip: keep showing the last state, retry
      }
      if (!stop) timer = window.setTimeout(poll, POLL_MS);
    };
    void poll();
    return () => {
      stop = true;
      window.clearTimeout(timer);
    };
  }, [token]);

  return (
    <div className="relative flex h-full flex-col bg-white font-sans text-neutral-900" style={{ ["--accent" as string]: accent }}>
      <div className="relative min-h-0 flex-1">
        {data && <TrackMap data={data} accent={accent} />}
        {!data && !error && <div className="flex h-full items-center justify-center text-sm text-neutral-500">Loading your delivery…</div>}
      </div>
      <StatusCard data={data} error={error} accent={accent} />
    </div>
  );
}

// ---- Status --------------------------------------------------------------------

const VEHICLE: Record<string, string> = { bike: "motorbike", scooter: "scooter", bicycle: "bicycle", car: "car" };

function headline(d: Tracking): { title: string; sub: string } {
  const name = d.rider?.firstName || "Your delivery partner";
  const place = d.pickup.name ?? "the store";
  switch (d.stage) {
    case "searching":
      return { title: "Finding a delivery partner", sub: `Your order from ${place} is confirmed.` };
    case "to_pickup":
      return { title: `${name} is on the way to ${place}`, sub: "They'll pick up your order next." };
    case "at_pickup":
      return { title: `${name} has reached ${place}`, sub: "Waiting for your order to be handed over." };
    case "to_drop":
      return { title: `${name} is on the way to you`, sub: "Your order has been picked up." };
    case "delivered":
      return { title: "Delivered", sub: `Enjoy your order from ${place}!` };
    case "cancelled":
      return { title: "Delivery cancelled", sub: "This order was cancelled." };
    case "unassigned":
      return { title: "No delivery partner available", sub: "Sorry — the platform will contact you about this order." };
  }
}

const STEPS: { stage: Stage; label: string }[] = [
  { stage: "searching", label: "Confirmed" },
  { stage: "to_pickup", label: "Partner assigned" },
  { stage: "to_drop", label: "Picked up" },
  { stage: "delivered", label: "Delivered" },
];
const ORDER: Stage[] = ["searching", "to_pickup", "at_pickup", "to_drop", "delivered"];

function StatusCard(props: { data: Tracking | null; error: string | null; accent: string }) {
  const { data, error, accent } = props;
  if (error) {
    return <div className="border-t border-neutral-200 p-4 text-sm text-neutral-600">{error}</div>;
  }
  if (!data) return null;
  const h = headline(data);
  const reached = ORDER.indexOf(data.stage);
  const at = (s: Stage) => data.timeline.find((t) => t.stage === s)?.at;
  const live = !FINAL.includes(data.stage);

  return (
    <div className="border-t border-neutral-200 bg-white px-4 pt-3 pb-2 shadow-[0_-6px_20px_rgba(0,0,0,0.06)]">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="text-[15px] leading-snug font-semibold">{h.title}</div>
          <div className="mt-0.5 text-[13px] text-neutral-500">{h.sub}</div>
        </div>
        {data.etaS != null && live && (
          <div className="shrink-0 rounded-lg px-2.5 py-1.5 text-center text-white" style={{ background: accent }}>
            <div className="text-lg leading-none font-bold">{Math.max(1, Math.round(data.etaS / 60))}</div>
            <div className="text-[10px] tracking-wide uppercase opacity-90">min</div>
          </div>
        )}
      </div>

      {data.stage !== "cancelled" && data.stage !== "unassigned" && (
        <ol className="mt-3 grid grid-cols-4 gap-1">
          {STEPS.map((s) => {
            const done = reached >= ORDER.indexOf(s.stage);
            const t = at(s.stage);
            return (
              <li key={s.stage} className="text-[11px]">
                <div className="h-1 rounded-full" style={{ background: done ? accent : "#e5e5e5" }} />
                <div className={`mt-1 ${done ? "font-medium text-neutral-800" : "text-neutral-400"}`}>{s.label}</div>
                {t && <div className="text-neutral-400">{new Date(t).toLocaleTimeString("en-IN", { hour: "numeric", minute: "2-digit" })}</div>}
              </li>
            );
          })}
        </ol>
      )}

      {data.rider?.firstName && (
        <div className="mt-3 flex items-center gap-2.5 rounded-lg bg-neutral-50 px-3 py-2">
          <div className="flex h-8 w-8 items-center justify-center rounded-full text-sm font-semibold text-white" style={{ background: accent }}>
            {data.rider.firstName[0]}
          </div>
          <div className="text-[13px]">
            <div className="font-medium">{data.rider.firstName}</div>
            <div className="text-neutral-500">Your delivery partner · {VEHICLE[data.rider.vehicle] ?? data.rider.vehicle}</div>
          </div>
          {live && data.rider.position && (
            <span className="ml-auto flex items-center gap-1.5 text-[11px] text-neutral-500">
              <span className="relative flex h-2 w-2">
                <span className="absolute inline-flex h-full w-full animate-ping rounded-full opacity-60" style={{ background: accent }} />
                <span className="relative inline-flex h-2 w-2 rounded-full" style={{ background: accent }} />
              </span>
              Live
            </span>
          )}
        </div>
      )}

      <div className="mt-2 text-center text-[10px] tracking-wide text-neutral-400">
        Live tracking by <span className="font-semibold text-neutral-500">Dispatch Engine</span>
      </div>
    </div>
  );
}

// ---- Map -----------------------------------------------------------------------

const empty: FeatureCollection = { type: "FeatureCollection", features: [] };

function line(coords: [number, number][]): FeatureCollection {
  return { type: "FeatureCollection", features: coords.length ? [{ type: "Feature", properties: {}, geometry: { type: "LineString", coordinates: coords } }] : [] };
}

function point(p: Point | undefined, props: Record<string, unknown> = {}): FeatureCollection {
  return { type: "FeatureCollection", features: p ? [{ type: "Feature", properties: props, geometry: { type: "Point", coordinates: [p.lng, p.lat] } }] : [] };
}

function TrackMap(props: { data: Tracking; accent: string }) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const ready = useRef(false);
  const latest = useRef(props.data);
  latest.current = props.data;
  const shown = useRef<Point | null>(null); // where the rider marker is drawn now
  const fittedFor = useRef(""); // the stage (and whether a rider was shown) the view was framed for

  useEffect(() => {
    if (!container.current) return;
    const d = latest.current;
    const map = new MapLibreMap({
      container: container.current,
      style: cityStyle("light"),
      center: [d.pickup.location.lng, d.pickup.location.lat],
      zoom: 13,
      maxBounds: BENGALURU_BOUNDS,
      attributionControl: { compact: true },
    });
    map.on("load", () => {
      for (const id of ["route", "leg", "pickup", "drop", "rider"]) map.addSource(id, { type: "geojson", data: empty });
      map.addLayer({ id: "route", type: "line", source: "route", layout: { "line-cap": "round" }, paint: { "line-color": "#737373", "line-width": 3, "line-dasharray": [1.5, 1.5] } });
      map.addLayer({ id: "leg", type: "line", source: "leg", layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": props.accent, "line-width": 5 } });
      map.addLayer({ id: "pickup", type: "circle", source: "pickup", paint: { "circle-radius": 8, "circle-color": "#ffffff", "circle-stroke-color": "#171717", "circle-stroke-width": 3 } });
      map.addLayer({ id: "drop", type: "circle", source: "drop", paint: { "circle-radius": 8, "circle-color": "#171717", "circle-stroke-color": "#ffffff", "circle-stroke-width": 3 } });
      map.addLayer({
        id: "labels",
        type: "symbol",
        source: "pickup",
        layout: { "text-field": ["get", "label"], "text-font": ["Noto Sans Medium"], "text-size": 12, "text-offset": [0, 1.4], "text-anchor": "top" },
        paint: { "text-color": "#171717", "text-halo-color": "#ffffff", "text-halo-width": 1.5 },
      });
      map.addLayer({
        id: "drop-label",
        type: "symbol",
        source: "drop",
        layout: { "text-field": "You", "text-font": ["Noto Sans Medium"], "text-size": 12, "text-offset": [0, 1.4], "text-anchor": "top" },
        paint: { "text-color": "#171717", "text-halo-color": "#ffffff", "text-halo-width": 1.5 },
      });
      map.addLayer({ id: "rider-halo", type: "circle", source: "rider", paint: { "circle-radius": 16, "circle-color": props.accent, "circle-opacity": 0.18 } });
      map.addLayer({ id: "rider", type: "circle", source: "rider", paint: { "circle-radius": 7, "circle-color": props.accent, "circle-stroke-color": "#ffffff", "circle-stroke-width": 2.5 } });
      ready.current = true;
      draw(map, latest.current);
    });
    const resize = new ResizeObserver(() => map.resize());
    resize.observe(container.current);
    mapRef.current = map;
    return () => {
      resize.disconnect();
      ready.current = false;
      map.remove();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const draw = (map: MapLibreMap, d: Tracking) => {
    const src = (id: string) => map.getSource(id) as GeoJSONSource | undefined;
    const picked = d.stage === "to_drop" || d.stage === "delivered";
    src("route")?.setData(d.route && !picked ? line(decodePolyline(d.route.polyline)) : empty);
    src("leg")?.setData(d.leg ? line(decodePolyline(d.leg.polyline)) : empty);
    src("pickup")?.setData(point(d.pickup.location, { label: d.pickup.name ?? "Pickup" }));
    src("drop")?.setData(point(d.drop.location));
    // Re-frame when the stage changes (or the partner first appears): the
    // partner and where they are heading next stay in view.
    const frame = `${d.stage}:${d.rider?.position ? 1 : 0}`;
    if (fittedFor.current !== frame) {
      const b = new LngLatBounds();
      const next = d.stage === "to_drop" ? [d.drop.location] : [d.pickup.location, d.drop.location];
      for (const p of [...next, d.rider?.position]) if (p) b.extend([p.lng, p.lat]);
      map.fitBounds(b, { padding: { top: 50, left: 50, right: 50, bottom: 80 }, maxZoom: 15, duration: fittedFor.current ? 800 : 0 });
      fittedFor.current = frame;
    }
    animateRider(map, d.rider?.position);
  };

  // Glide the rider from where it is drawn to its new position, instead of
  // jumping every few seconds.
  const animateRider = (map: MapLibreMap, to: Point | undefined) => {
    const src = map.getSource("rider") as GeoJSONSource | undefined;
    if (!src) return;
    if (!to) {
      shown.current = null;
      src.setData(empty);
      return;
    }
    const from = shown.current ?? to;
    const start = performance.now();
    const step = (now: number) => {
      const t = Math.min(1, (now - start) / (POLL_MS * 0.9));
      const p = { lat: from.lat + (to.lat - from.lat) * t, lng: from.lng + (to.lng - from.lng) * t };
      shown.current = p;
      src.setData(point(p));
      if (t < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  };

  useEffect(() => {
    if (mapRef.current && ready.current) draw(mapRef.current, props.data);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.data]);

  // MapLibre's stylesheet makes its container position: relative, so the
  // absolute fill goes on a wrapper.
  return (
    <div className="absolute inset-0">
      <div ref={container} className="h-full w-full" />
    </div>
  );
}
