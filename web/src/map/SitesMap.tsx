import { useEffect, useRef } from "react";
import { Map as MapLibreMap, NavigationControl, type GeoJSONSource, type MapMouseEvent } from "maplibre-gl";
import "./setup";
import type { FeatureCollection } from "geojson";
import { BENGALURU_BOUNDS, BENGALURU_CENTER, cityStyle } from "./style";
import type { Point } from "../live/messages";

export type SitePin = { id: string; name: string; location: Point; active: boolean; openJobs: number };

/** An app's sites (pickup points) on the map. Clicking the map places a new
 *  site's pin (when placing is on); clicking a site selects it. */
export function SitesMap(props: {
  sites: SitePin[];
  draft: Point | null;
  placing: boolean;
  selectedId: string | null;
  onPlace: (p: Point) => void;
  onSelect: (id: string) => void;
}) {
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
      zoom: 11,
      minZoom: 9,
      maxZoom: 17,
      maxBounds: BENGALURU_BOUNDS,
      attributionControl: { compact: true },
    });
    map.addControl(new NavigationControl({ showCompass: false }), "top-right");
    map.on("load", () => {
      map.addSource("sites", { type: "geojson", data: sitesGeoJSON(latest.current) });
      map.addSource("draft", { type: "geojson", data: draftGeoJSON(latest.current.draft) });
      map.addLayer({
        id: "sites",
        type: "circle",
        source: "sites",
        paint: {
          "circle-radius": ["case", ["get", "selected"], 9, 7],
          "circle-color": ["case", ["get", "active"], "#f8fafc", "#404040"],
          "circle-stroke-color": ["case", ["get", "active"], "#ef4444", "#737373"],
          "circle-stroke-width": ["case", ["get", "selected"], 4, 3],
        },
      });
      map.addLayer({
        id: "sites-label",
        type: "symbol",
        source: "sites",
        layout: {
          "text-field": ["get", "label"],
          "text-font": ["Noto Sans Medium"],
          "text-size": 12,
          "text-offset": [0, 1.3],
          "text-anchor": "top",
        },
        paint: { "text-color": "#f5f5f5", "text-halo-color": "#000000", "text-halo-width": 1.5 },
      });
      map.addLayer({
        id: "draft",
        type: "circle",
        source: "draft",
        paint: { "circle-radius": 8, "circle-color": "#ef4444", "circle-stroke-color": "#f8fafc", "circle-stroke-width": 3 },
      });
      loaded.current = true;
    });
    map.on("click", (e: MapMouseEvent) => {
      const hit = map.queryRenderedFeatures(e.point, { layers: ["sites"] })[0];
      if (hit) {
        latest.current.onSelect(String(hit.properties?.id));
      } else if (latest.current.placing) {
        latest.current.onPlace({ lat: e.lngLat.lat, lng: e.lngLat.lng });
      }
    });
    map.on("mouseenter", "sites", () => (map.getCanvas().style.cursor = "pointer"));
    map.on("mouseleave", "sites", () => (map.getCanvas().style.cursor = latest.current.placing ? "crosshair" : ""));
    const resize = new ResizeObserver(() => map.resize());
    resize.observe(container.current);
    mapRef.current = map;
    return () => {
      resize.disconnect();
      loaded.current = false;
      map.remove();
    };
  }, []);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !loaded.current) return;
    (map.getSource("sites") as GeoJSONSource | undefined)?.setData(sitesGeoJSON(props));
    (map.getSource("draft") as GeoJSONSource | undefined)?.setData(draftGeoJSON(props.draft));
    map.getCanvas().style.cursor = props.placing ? "crosshair" : "";
  }, [props]);

  // Fly to a site when it is selected from the list.
  useEffect(() => {
    const site = props.sites.find((s) => s.id === props.selectedId);
    if (site && mapRef.current) mapRef.current.easeTo({ center: [site.location.lng, site.location.lat], zoom: Math.max(mapRef.current.getZoom(), 13) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.selectedId]);

  return <div ref={container} className="h-full w-full" />;
}

function sitesGeoJSON(p: { sites: SitePin[]; selectedId: string | null }): FeatureCollection {
  return {
    type: "FeatureCollection",
    features: p.sites.map((s) => ({
      type: "Feature",
      properties: {
        id: s.id,
        active: s.active,
        selected: s.id === p.selectedId,
        label: s.openJobs > 0 ? `${s.name} · ${s.openJobs} open` : s.name,
      },
      geometry: { type: "Point", coordinates: [s.location.lng, s.location.lat] },
    })),
  };
}

function draftGeoJSON(d: Point | null): FeatureCollection {
  return {
    type: "FeatureCollection",
    features: d ? [{ type: "Feature", properties: {}, geometry: { type: "Point", coordinates: [d.lng, d.lat] } }] : [],
  };
}
