import { useEffect, useRef } from "react";
import {
  Map as MapLibreMap,
  NavigationControl,
  ScaleControl,
  addProtocol,
  setWorkerUrl,
  type GeoJSONSource,
} from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre parses map tiles in a background Web Worker loaded from a
// separate file. Vite's dependency pre-bundling moves MapLibre's main file
// but not the worker, so MapLibre can't find it on its own. Importing the
// worker with "?url" makes Vite serve it (dev) and copy it (build), and
// tells us its real URL.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { Protocol } from "pmtiles";
import type { FeatureCollection, Point } from "geojson";
import { BENGALURU_BOUNDS, BENGALURU_CENTER, cityStyle } from "./style";
import type { RidersSnapshot } from "../live/messages";

setWorkerUrl(workerUrl);

// Teach MapLibre to read "pmtiles://" URLs: it fetches only the byte ranges
// of the single local .pmtiles file that the current view needs.
const pmtiles = new Protocol();
addProtocol("pmtiles", pmtiles.tile);

const RIDERS = "riders";

/**
 * The live city map. WebGL-rendered (MapLibre): riders are one GeoJSON
 * source drawn by the GPU, updated in place once per snapshot — not one
 * React element per rider — so 10,000 moving riders stay smooth.
 */
export function CityMap(props: { riders: RidersSnapshot | null }) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const loaded = useRef(false);
  const latest = useRef<RidersSnapshot | null>(null);

  useEffect(() => {
    if (!container.current) return;

    const map = new MapLibreMap({
      container: container.current,
      style: cityStyle(),
      center: BENGALURU_CENTER,
      zoom: 11,
      minZoom: 9,
      maxZoom: 17,
      maxBounds: BENGALURU_BOUNDS,
      attributionControl: { compact: false },
    });
    map.addControl(new NavigationControl({ showCompass: false }), "top-right");
    map.addControl(new ScaleControl({ unit: "metric" }), "bottom-left");

    map.on("load", () => {
      map.addSource(RIDERS, { type: "geojson", data: toGeoJSON(latest.current) });
      map.addLayer({
        id: RIDERS,
        type: "circle",
        source: RIDERS,
        paint: {
          // Bigger dots when zoomed in.
          "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 1.5, 12, 3, 15, 6],
          "circle-color": "#ef4444", // available (more statuses arrive in Phase 2)
          "circle-opacity": 0.9,
          "circle-stroke-color": "#0a0a0a",
          "circle-stroke-width": ["interpolate", ["linear"], ["zoom"], 9, 0, 12, 0.5, 15, 1.5],
        },
      });
      loaded.current = true;
    });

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

  // Push each new snapshot into the map's data source.
  useEffect(() => {
    latest.current = props.riders;
    const map = mapRef.current;
    if (!map || !loaded.current) return;
    (map.getSource(RIDERS) as GeoJSONSource | undefined)?.setData(toGeoJSON(props.riders));
  }, [props.riders]);

  return <div ref={container} className="h-full w-full" />;
}

function toGeoJSON(snapshot: RidersSnapshot | null): FeatureCollection<Point> {
  const features: FeatureCollection<Point>["features"] = [];
  if (snapshot) {
    for (let i = 0; i < snapshot.ids.length; i++) {
      features.push({
        type: "Feature",
        properties: { id: snapshot.ids[i] },
        geometry: { type: "Point", coordinates: [snapshot.coords[2 * i]!, snapshot.coords[2 * i + 1]!] },
      });
    }
  }
  return { type: "FeatureCollection", features };
}
