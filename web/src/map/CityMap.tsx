import { useEffect, useRef } from "react";
import {
  Map as MapLibreMap,
  NavigationControl,
  ScaleControl,
  addProtocol,
  setWorkerUrl,
} from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre parses map tiles in a background Web Worker loaded from a
// separate file. Vite's dependency pre-bundling moves MapLibre's main file
// but not the worker, so MapLibre can't find it on its own. Importing the
// worker with "?url" makes Vite serve it (dev) and copy it (build), and
// tells us its real URL.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { Protocol } from "pmtiles";
import { BENGALURU_BOUNDS, BENGALURU_CENTER, cityStyle } from "./style";

setWorkerUrl(workerUrl);

// Teach MapLibre to read "pmtiles://" URLs: it fetches only the byte ranges
// of the single local .pmtiles file that the current view needs.
const pmtiles = new Protocol();
addProtocol("pmtiles", pmtiles.tile);

/**
 * The live city map. WebGL-rendered (MapLibre), so later phases can draw
 * thousands of moving riders smoothly.
 */
export function CityMap() {
  const container = useRef<HTMLDivElement>(null);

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

    return () => map.remove();
  }, []);

  return <div ref={container} className="h-full w-full" />;
}
