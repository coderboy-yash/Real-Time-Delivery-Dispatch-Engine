import type { StyleSpecification } from "maplibre-gl";
import { layers, namedFlavor } from "@protomaps/basemaps";

// Everything is served locally from web/public/basemap/ (built by
// scripts/build-basemap.sh), so the map works with no internet connection.
const base = `${window.location.origin}/basemap`;

/** Background map style for Bengaluru: tiles, fonts and icons all local.
 *  "black" is the console theme: muted grey roads so red riders stand out. */
export function cityStyle(flavor: "light" | "dark" | "black" = "black"): StyleSpecification {
  return {
    version: 8,
    glyphs: `${base}/fonts/{fontstack}/{range}.pbf`,
    sprite: `${base}/sprites/${flavor}`,
    sources: {
      protomaps: {
        type: "vector",
        url: `pmtiles://${base}/bengaluru.pmtiles`,
        attribution:
          '<a href="https://protomaps.com">Protomaps</a> © <a href="https://www.openstreetmap.org/copyright">OpenStreetMap contributors</a>',
      },
    },
    layers: layers("protomaps", namedFlavor(flavor), { lang: "en" }),
  };
}

/** Centre of Bengaluru and the area the map is limited to (matches area.env). */
export const BENGALURU_CENTER: [number, number] = [77.5946, 12.9716];
export const BENGALURU_BOUNDS: [[number, number], [number, number]] = [
  [77.4, 12.8],
  [77.85, 13.2],
];
