import { useEffect, useRef } from "react";
import {
  Map as MapLibreMap,
  NavigationControl,
  ScaleControl,
  addProtocol,
  setWorkerUrl,
  type GeoJSONSource,
  type MapMouseEvent,
} from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre parses map tiles in a background Web Worker loaded from a
// separate file. Vite's dependency pre-bundling moves MapLibre's main file
// but not the worker, so MapLibre can't find it on its own. Importing the
// worker with "?url" makes Vite serve it (dev) and copy it (build), and
// tells us its real URL.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { Protocol } from "pmtiles";
import type { Feature, FeatureCollection, Geometry } from "geojson";
import { BENGALURU_BOUNDS, BENGALURU_CENTER, cityStyle } from "./style";
import type { Job, Point, RidersSnapshot, Zone } from "../live/messages";
import { instanceColor } from "../lib/instanceColors";
import { decodePolyline } from "../lib/polyline";

setWorkerUrl(workerUrl);

// Teach MapLibre to read "pmtiles://" URLs: it fetches only the byte ranges
// of the single local .pmtiles file that the current view needs.
const pmtiles = new Protocol();
addProtocol("pmtiles", pmtiles.tile);

export type Draft = { pickup: Point | null; drop: Point | null };

type Props = {
  riders: RidersSnapshot | null;
  jobs: Job[];
  selectedJobId: string | null;
  draft: Draft | null; // a job being created: clicks place pickup, then drop
  zones: Zone[] | null; // city zones and which dispatch instance owns each
  showZones: boolean;
  onMapClick: (p: Point) => void;
  onSelectJob: (id: string) => void;
};

const OPEN: Job["status"][] = ["SEARCHING", "OFFERED", "ASSIGNED", "AT_PICKUP", "PICKED_UP"];

/**
 * The live city map. Everything is drawn by the GPU (MapLibre layers fed
 * from GeoJSON sources updated in place), not as React elements, so a
 * thousand moving riders and dozens of jobs stay smooth.
 */
export function CityMap(props: Props) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const loaded = useRef(false);
  const latest = useRef(props);
  latest.current = props;

  useEffect(() => {
    if (!container.current) return;

    const map = new MapLibreMap({
      container: container.current,
      style: cityStyle(),
      center: BENGALURU_CENTER,
      zoom: 11.5,
      minZoom: 9,
      maxZoom: 17,
      maxBounds: BENGALURU_BOUNDS,
      attributionControl: { compact: false },
    });
    map.addControl(new NavigationControl({ showCompass: false }), "top-right");
    map.addControl(new ScaleControl({ unit: "metric" }), "bottom-left");

    map.on("load", () => {
      const empty: FeatureCollection = { type: "FeatureCollection", features: [] };
      for (const id of ["zones", "routes", "links", "riders", "stops", "draft"]) {
        map.addSource(id, { type: "geojson", data: empty });
      }

      // City zones, tinted by the dispatch instance that owns them.
      map.addLayer({
        id: "zones-fill",
        type: "fill",
        source: "zones",
        paint: { "fill-color": ["get", "color"], "fill-opacity": ["case", ["get", "owned"], 0.13, 0.05] },
      });
      map.addLayer({
        id: "zones-line",
        type: "line",
        source: "zones",
        paint: { "line-color": ["get", "color"], "line-opacity": 0.55, "line-width": 1 },
      });

      // Pickup -> drop road route of each open job; the selected one bright.
      map.addLayer({
        id: "routes",
        type: "line",
        source: "routes",
        layout: { "line-cap": "round", "line-join": "round" },
        paint: {
          "line-color": ["case", ["get", "selected"], "#f8fafc", "#ef4444"],
          "line-width": ["case", ["get", "selected"], 4, 1.5],
          "line-opacity": ["case", ["get", "selected"], 0.95, 0.35],
        },
      });
      // Assigned rider -> where they are heading (pickup, then drop).
      map.addLayer({
        id: "links",
        type: "line",
        source: "links",
        paint: {
          "line-color": "#fbbf24",
          "line-width": ["case", ["get", "selected"], 2.5, 1.2],
          "line-opacity": ["case", ["get", "selected"], 1, 0.6],
          "line-dasharray": [2, 2],
        },
      });
      map.addLayer({
        id: "riders",
        type: "circle",
        source: "riders",
        paint: {
          "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 2, 12, 3.5, 15, 7],
          "circle-color": ["match", ["get", "s"], "o", "#fbbf24", "j", "#f8fafc", "#ef4444"],
          "circle-stroke-color": "#000000",
          "circle-stroke-width": ["interpolate", ["linear"], ["zoom"], 9, 0.3, 13, 1, 15, 1.5],
        },
      });
      // Pickup (start) and drop (end) of each open job.
      map.addLayer({
        id: "stops",
        type: "circle",
        source: "stops",
        paint: {
          "circle-radius": ["case", ["get", "selected"], 9, 5],
          "circle-color": ["match", ["get", "kind"], "pickup", "#f8fafc", "#000000"],
          "circle-stroke-color": ["match", ["get", "kind"], "pickup", "#ef4444", "#f8fafc"],
          "circle-stroke-width": ["case", ["get", "selected"], 3, 2],
        },
      });
      map.addLayer({
        id: "stops-label",
        type: "symbol",
        source: "stops",
        filter: ["get", "selected"],
        layout: {
          "text-field": ["match", ["get", "kind"], "pickup", "P", "D"],
          "text-font": ["Noto Sans Medium"],
          "text-size": 11,
          "text-allow-overlap": true,
        },
        paint: { "text-color": ["match", ["get", "kind"], "pickup", "#b91c1c", "#f8fafc"] },
      });
      // The job being drawn by the user.
      map.addLayer({
        id: "draft",
        type: "circle",
        source: "draft",
        paint: {
          "circle-radius": 10,
          "circle-color": ["match", ["get", "kind"], "pickup", "#f8fafc", "#000000"],
          "circle-stroke-color": "#ef4444",
          "circle-stroke-width": 3,
        },
      });
      map.addLayer({
        id: "draft-label",
        type: "symbol",
        source: "draft",
        layout: {
          "text-field": ["match", ["get", "kind"], "pickup", "P", "D"],
          "text-font": ["Noto Sans Medium"],
          "text-size": 12,
          "text-allow-overlap": true,
        },
        paint: { "text-color": ["match", ["get", "kind"], "pickup", "#b91c1c", "#f8fafc"] },
      });

      loaded.current = true;
      render(map, latest.current);
    });

    map.on("click", (e: MapMouseEvent) => {
      const p = latest.current;
      if (p.draft) {
        p.onMapClick({ lat: e.lngLat.lat, lng: e.lngLat.lng });
        return;
      }
      const hit = map.queryRenderedFeatures(e.point, { layers: ["stops", "routes"] })[0];
      const id = hit?.properties?.["job"];
      if (typeof id === "string") p.onSelectJob(id);
    });
    map.on("mouseenter", "stops", () => (map.getCanvas().style.cursor = "pointer"));
    map.on("mouseleave", "stops", () => (map.getCanvas().style.cursor = latest.current.draft ? "crosshair" : ""));

    mapRef.current = map;
    // Development only: lets the browser console (and automated checks)
    // inspect the live map. Removed from production builds.
    if (import.meta.env.DEV) (window as unknown as { __map?: MapLibreMap }).__map = map;
    return () => {
      loaded.current = false;
      mapRef.current = null;
      map.remove();
    };
  }, []);

  // Re-render the data layers whenever the inputs change.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !loaded.current) return;
    render(map, props);
    map.getCanvas().style.cursor = props.draft ? "crosshair" : "";
  }, [props.riders, props.jobs, props.selectedJobId, props.draft, props.zones, props.showZones]); // eslint-disable-line react-hooks/exhaustive-deps

  // Fly to a newly selected job.
  useEffect(() => {
    const map = mapRef.current;
    const job = props.jobs.find((j) => j.id === props.selectedJobId);
    if (!map || !job) return;
    map.easeTo({ center: [job.pickup.lng, job.pickup.lat], zoom: Math.max(map.getZoom(), 13), duration: 800 });
  }, [props.selectedJobId]); // eslint-disable-line react-hooks/exhaustive-deps

  return <div ref={container} className="h-full w-full" />;
}

function render(map: MapLibreMap, p: Props) {
  const set = (id: string, features: Feature<Geometry>[]) =>
    (map.getSource(id) as GeoJSONSource | undefined)?.setData({ type: "FeatureCollection", features });

  // Riders, and where each one is (to draw rider -> target lines).
  const riderPos = new Map<string, [number, number]>();
  const riders: Feature<Geometry>[] = [];
  const snap = p.riders;
  if (snap) {
    for (let i = 0; i < snap.ids.length; i++) {
      const pos: [number, number] = [snap.coords[2 * i]!, snap.coords[2 * i + 1]!];
      riderPos.set(snap.ids[i]!, pos);
      riders.push({
        type: "Feature",
        properties: { id: snap.ids[i], s: snap.states[i] ?? "a" },
        geometry: { type: "Point", coordinates: pos },
      });
    }
  }
  // Busy riders drawn last, so they sit on top of available ones.
  riders.sort((a, b) => (a.properties?.["s"] === "a" ? 0 : 1) - (b.properties?.["s"] === "a" ? 0 : 1));
  set("riders", riders);

  const routes: Feature<Geometry>[] = [];
  const links: Feature<Geometry>[] = [];
  const stops: Feature<Geometry>[] = [];
  for (const job of p.jobs) {
    const selected = job.id === p.selectedJobId;
    if (!OPEN.includes(job.status) && !selected) continue;
    const props = { job: job.id, selected };
    if (job.route) {
      routes.push({ type: "Feature", properties: props, geometry: { type: "LineString", coordinates: decodePolyline(job.route.polyline) } });
    }
    const pickup: [number, number] = [job.pickup.lng, job.pickup.lat];
    const drop: [number, number] = [job.drop.lng, job.drop.lat];
    stops.push({ type: "Feature", properties: { ...props, kind: "drop" }, geometry: { type: "Point", coordinates: drop } });
    stops.push({ type: "Feature", properties: { ...props, kind: "pickup" }, geometry: { type: "Point", coordinates: pickup } });

    const riderAt = job.riderId ? riderPos.get(job.riderId) : undefined;
    if (riderAt && (job.status === "ASSIGNED" || job.status === "AT_PICKUP" || job.status === "PICKED_UP")) {
      const target = job.status === "PICKED_UP" ? drop : pickup;
      links.push({ type: "Feature", properties: props, geometry: { type: "LineString", coordinates: [riderAt, target] } });
    }
  }
  // Selected job drawn on top.
  const bySelected = (a: Feature<Geometry>, b: Feature<Geometry>) =>
    Number(a.properties?.["selected"]) - Number(b.properties?.["selected"]);
  set("routes", routes.sort(bySelected));
  set("links", links.sort(bySelected));
  set("stops", stops.sort(bySelected));

  const zones: Feature<Geometry>[] = [];
  if (p.showZones) {
    for (const z of p.zones ?? []) {
      zones.push({
        type: "Feature",
        properties: { id: z.id, owned: z.owner !== "", color: z.owner ? instanceColor(z.owner) : "#525252" },
        geometry: { type: "Polygon", coordinates: [z.ring] },
      });
    }
  }
  set("zones", zones);

  const draft: Feature<Geometry>[] = [];
  if (p.draft?.pickup) {
    draft.push({ type: "Feature", properties: { kind: "pickup" }, geometry: { type: "Point", coordinates: [p.draft.pickup.lng, p.draft.pickup.lat] } });
  }
  if (p.draft?.drop) {
    draft.push({ type: "Feature", properties: { kind: "drop" }, geometry: { type: "Point", coordinates: [p.draft.drop.lng, p.draft.drop.lat] } });
  }
  set("draft", draft);
}
