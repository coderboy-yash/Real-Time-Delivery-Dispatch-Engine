import { useEffect, useMemo, useRef, useState } from "react";
import { LngLatBounds, Map as MapLibreMap, type GeoJSONSource } from "maplibre-gl";
import "../map/setup";
import type { FeatureCollection } from "geojson";
import { BENGALURU_BOUNDS, cityStyle } from "../map/style";
import { decodePolyline } from "../lib/polyline";
import { RoadPath, distM, type LngLat } from "./path";
import { vehicleImages } from "./vehicles";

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
  searchingS?: number; // while finding a partner: how long so far
  searchTimeoutS?: number; // and when the engine gives up (all partners busy)
  conditions?: "rain" | "heavy_rain";
  timeline: { stage: Stage; at: string }[];
};

/** After this long without a partner, tell the customer partners are busy. */
const BUSY_AFTER_S = 90;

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
    case "searching": {
      const waited = d.searchingS ?? 0;
      if (waited < BUSY_AFTER_S) return { title: "Finding a delivery partner", sub: `Your order from ${place} is confirmed.` };
      const left = Math.max(1, Math.ceil(((d.searchTimeoutS ?? 300) - waited) / 60));
      const why = d.conditions ? "Delivery partners nearby are busy because of the rain" : "All delivery partners nearby are busy right now";
      return { title: why, sub: `We're still trying — for up to ${left} more min. Thanks for waiting.` };
    }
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
      return {
        title: "No delivery partner available",
        sub: d.conditions
          ? "Every partner nearby stayed busy (rain is slowing deliveries). Your order wasn't sent out."
          : "Every partner nearby stayed busy (high demand). Your order wasn't sent out.",
      };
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

      {data.conditions && live && (
        <div className="mt-2 rounded-md bg-sky-50 px-2.5 py-1.5 text-[12px] text-sky-800">
          {data.conditions === "heavy_rain" ? "Heavy rain" : "Rain"} in your area — times include extra margin, and your partner will ride safely.
        </div>
      )}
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

/** The part of a road still ahead of the vehicle at `pos`. The leg from the
 *  server can be a few seconds old (it starts where the rider WAS), so it is
 *  always cut at the vehicle — otherwise the line trails behind it. */
function ahead(path: RoadPath | null, pos: LngLat | null): FeatureCollection {
  if (!path) return empty;
  if (!pos) return line(path.pts);
  const p = path.project(pos);
  return line(path.from(p.off < 80 ? p.s : 0));
}

function line(coords: [number, number][]): FeatureCollection {
  return coords.length > 1
    ? { type: "FeatureCollection", features: [{ type: "Feature", properties: {}, geometry: { type: "LineString", coordinates: coords } }] }
    : empty;
}

function point(p: Point | LngLat | undefined, props: Record<string, unknown> = {}): FeatureCollection {
  if (!p) return empty;
  const c: LngLat = Array.isArray(p) ? p : [p.lng, p.lat];
  return { type: "FeatureCollection", features: [{ type: "Feature", properties: props, geometry: { type: "Point", coordinates: c } }] };
}

/** The live map: the partner's vehicle glides along the road towards the
 *  next stop, facing the way it travels, eating the route line behind it. */
function TrackMap(props: { data: Tracking; accent: string }) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const ready = useRef(false);
  const latest = useRef(props.data);
  latest.current = props.data;
  const fittedFor = useRef(""); // the stage (and whether a rider was shown) the view was framed for

  // Vehicle motion state.
  const shown = useRef<LngLat | null>(null); // where the vehicle is drawn
  const facing = useRef<"left" | "right">("left");
  const tilt = useRef(0); // icon rotation in degrees (clockwise), smoothed
  const road = useRef<RoadPath | null>(null); // the leg the vehicle is following
  const roadTo = useRef<string>(""); // and where that leg leads (pickup | drop)
  const anim = useRef(0); // requestAnimationFrame id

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
      map.addLayer({ id: "route", type: "line", source: "route", layout: { "line-cap": "round" }, paint: { "line-color": "#a3a3a3", "line-width": 3, "line-dasharray": [1.5, 1.5] } });
      map.addLayer({ id: "leg-casing", type: "line", source: "leg", layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": "#ffffff", "line-width": 8 } });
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
      // A dot until the vehicle pictures are ready — the map never waits.
      map.addLayer({ id: "rider-dot", type: "circle", source: "rider", paint: { "circle-radius": 7, "circle-color": props.accent, "circle-stroke-color": "#fff", "circle-stroke-width": 2.5 } });
      ready.current = true;
      draw(map, latest.current);

      // Every vehicle type, both ways (the partner, and so the vehicle, is
      // known only once one is assigned); then swap the dot for the vehicle.
      void Promise.all(
        ["scooter", "bike", "bicycle", "car"].map(async (v) => {
          const img = await vehicleImages(v, props.accent);
          map.addImage(`vehicle-${v}-left`, img.left, { pixelRatio: 2 });
          map.addImage(`vehicle-${v}-right`, img.right, { pixelRatio: 2 });
        }),
      )
        .then(() => {
          if (!mapRef.current) return;
          map.addLayer({
            id: "rider",
            type: "symbol",
            source: "rider",
            layout: {
              "icon-image": ["get", "icon"],
              "icon-size": ["interpolate", ["linear"], ["zoom"], 11, 0.7, 14, 1, 16, 1.25],
              "icon-anchor": "center",
              "icon-rotate": ["get", "rotate"],
              "icon-rotation-alignment": "map",
              "icon-allow-overlap": true,
              "icon-ignore-placement": true,
            },
          });
          map.removeLayer("rider-dot");
        })
        .catch(() => {}); // keep the dot
    });
    const resize = new ResizeObserver(() => map.resize());
    resize.observe(container.current);
    mapRef.current = map;
    return () => {
      cancelAnimationFrame(anim.current);
      resize.disconnect();
      ready.current = false;
      map.remove();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const src = (map: MapLibreMap, id: string) => map.getSource(id) as GeoJSONSource | undefined;

  // Turn the vehicle to the road's heading. The picture is a side view, so
  // it is never drawn upside down: heading east it faces right tilted up to
  // ±90°, heading west it faces left. `ahead` is a point a little further
  // along the way (the road under the vehicle, not GPS jitter).
  const placeVehicle = (map: MapLibreMap, at: LngLat | null, ahead?: LngLat) => {
    if (at && ahead) {
      const dx = (ahead[0] - at[0]) * 111_320 * Math.cos((at[1] * Math.PI) / 180);
      const dy = (ahead[1] - at[1]) * 110_540;
      if (Math.hypot(dx, dy) > 0.5) {
        const theta = (Math.atan2(dy, dx) * 180) / Math.PI; // 0 = east, 90 = north
        // A little hysteresis around straight north/south so it doesn't flip-flop.
        if (theta > -80 && theta < 80) facing.current = "right";
        else if (theta > 100 || theta < -100) facing.current = "left";
        const want = facing.current === "right" ? -theta : -(theta > 0 ? theta - 180 : theta + 180);
        let diff = want - tilt.current;
        diff = ((diff + 540) % 360) - 180;
        tilt.current += diff * 0.25; // ease into turns
      }
    }
    shown.current = at;
    const v = latest.current.rider?.vehicle || "scooter";
    src(map, "rider")?.setData(at ? point(at, { icon: `vehicle-${v}-${facing.current}`, rotate: tilt.current }) : empty);
  };

  const draw = (map: MapLibreMap, d: Tracking) => {
    const picked = d.stage === "to_drop" || d.stage === "delivered";
    src(map, "route")?.setData(d.route && !picked ? line(decodePolyline(d.route.polyline)) : empty);
    src(map, "pickup")?.setData(point(d.pickup.location, { label: d.pickup.name ?? "Pickup" }));
    src(map, "drop")?.setData(point(d.drop.location));

    // Re-frame when the stage changes (or the partner first appears): the
    // partner and where they are heading next stay in view.
    const frame = `${d.stage}:${d.rider?.position ? 1 : 0}`;
    if (fittedFor.current !== frame) {
      const b = new LngLatBounds();
      const next = d.stage === "to_drop" || d.stage === "delivered" ? [d.drop.location] : [d.pickup.location, d.drop.location];
      for (const p of [...next, d.rider?.position]) if (p) b.extend([p.lng, p.lat]);
      map.fitBounds(b, { padding: { top: 70, left: 60, right: 60, bottom: 110 }, maxZoom: 15.5, duration: fittedFor.current ? 800 : 0 });
      fittedFor.current = frame;
    }

    cancelAnimationFrame(anim.current);
    const newLeg = d.leg ? new RoadPath(decodePolyline(d.leg.polyline)) : null;

    if (d.stage === "delivered") {
      // Journey's end: park at the customer's door.
      road.current = null;
      src(map, "leg")?.setData(empty);
      tilt.current = 0; // parked: level
      placeVehicle(map, [d.drop.location.lng, d.drop.location.lat]);
      return;
    }
    const target: LngLat | null = d.rider?.position ? [d.rider.position.lng, d.rider.position.lat] : null;
    if (!target) {
      road.current = null;
      src(map, "leg")?.setData(empty);
      placeVehicle(map, null);
      return;
    }
    if (d.stage === "at_pickup") {
      // Waiting at the restaurant: parked, level.
      road.current = null;
      roadTo.current = "";
      src(map, "leg")?.setData(empty);
      tilt.current = 0;
      placeVehicle(map, target);
      return;
    }
    const from = shown.current;
    if (d.leg?.to !== roadTo.current) {
      // New destination (e.g. picked up): show the new route at once; the
      // vehicle glides straight to its reported spot.
      road.current = null;
      roadTo.current = d.leg?.to ?? "";
      src(map, "leg")?.setData(ahead(newLeg, from));
    }
    if (!from || distM(from, target) > 3000) {
      // First sighting (or a big jump): appear there, facing along its road.
      tilt.current = 0;
      placeVehicle(map, target, newLeg ? newLeg.at(12) : undefined);
      road.current = newLeg;
      src(map, "leg")?.setData(ahead(newLeg, target));
      return;
    }

    // Follow the road we were already showing, if the new position is on it
    // and ahead of us; otherwise glide straight (e.g. the leg was re-planned).
    const path = road.current;
    const start = path?.project(from);
    const end = path?.project(target);
    const alongRoad = path && start && end && end.off < 60 && end.s >= start.s;
    const startedAt = performance.now();
    const duration = POLL_MS * 0.95;
    const step = (now: number) => {
      const t = Math.min(1, (now - startedAt) / duration);
      let at: LngLat;
      let nextPt: LngLat;
      if (alongRoad) {
        const s = start.s + (end.s - start.s) * t;
        at = path.at(s);
        nextPt = path.at(s + 12); // heading of the road just ahead
        src(map, "leg")?.setData(line(path.from(s)));
      } else {
        at = [from[0] + (target[0] - from[0]) * t, from[1] + (target[1] - from[1]) * t];
        nextPt = target;
        src(map, "leg")?.setData(ahead(newLeg ?? path, at));
      }
      placeVehicle(map, at, nextPt);
      if (t < 1) {
        anim.current = requestAnimationFrame(step);
      } else {
        road.current = newLeg;
        src(map, "leg")?.setData(ahead(newLeg, at));
      }
    };
    anim.current = requestAnimationFrame(step);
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
