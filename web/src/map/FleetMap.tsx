import { useEffect, useRef } from "react";
import { Map as MapLibreMap, NavigationControl, type GeoJSONSource } from "maplibre-gl";
import "./setup";
import type { FeatureCollection } from "geojson";
import { BENGALURU_BOUNDS, BENGALURU_CENTER, cityStyle } from "./style";
import type { Agent } from "../partner/api";

/** One app's own agents on the map, coloured by status (same colours as the
 *  operations map: red available, amber offered, white on a job). */
export function FleetMap(props: { agents: Agent[] }) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const loaded = useRef(false);
  const latest = useRef(props.agents);
  latest.current = props.agents;

  useEffect(() => {
    if (!container.current) return;
    const map = new MapLibreMap({
      container: container.current,
      style: cityStyle(),
      center: BENGALURU_CENTER,
      zoom: 10.6,
      minZoom: 9,
      maxZoom: 16,
      maxBounds: BENGALURU_BOUNDS,
      attributionControl: { compact: true },
    });
    map.addControl(new NavigationControl({ showCompass: false }), "top-right");
    map.on("load", () => {
      map.addSource("agents", { type: "geojson", data: toGeoJSON(latest.current) });
      map.addLayer({
        id: "agents",
        type: "circle",
        source: "agents",
        paint: {
          "circle-radius": ["interpolate", ["linear"], ["zoom"], 9, 2.5, 12, 4, 15, 7],
          "circle-color": ["match", ["get", "status"], "offered", "#fbbf24", "on_job", "#f8fafc", "#ef4444"],
          "circle-stroke-color": "#000000",
          "circle-stroke-width": 1,
        },
      });
      loaded.current = true;
    });
    mapRef.current = map;
    // The panel's height follows the column beside it: keep the map in step.
    const resize = new ResizeObserver(() => map.resize());
    resize.observe(container.current);
    return () => {
      resize.disconnect();
      loaded.current = false;
      map.remove();
    };
  }, []);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !loaded.current) return;
    (map.getSource("agents") as GeoJSONSource | undefined)?.setData(toGeoJSON(props.agents));
  }, [props.agents]);

  return <div ref={container} className="h-full w-full" />;
}

function toGeoJSON(agents: Agent[]): FeatureCollection {
  return {
    type: "FeatureCollection",
    features: agents
      .filter((a) => a.position)
      .map((a) => ({
        type: "Feature",
        properties: { id: a.id, status: a.status },
        geometry: { type: "Point", coordinates: [a.position!.lng, a.position!.lat] },
      })),
  };
}
