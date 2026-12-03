import { addProtocol, setWorkerUrl } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre parses map tiles in a background Web Worker loaded from a
// separate file. Vite's dependency pre-bundling moves MapLibre's main file
// but not the worker, so MapLibre can't find it on its own. Importing the
// worker with "?url" makes Vite serve it (dev) and copy it (build), and
// tells us its real URL.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { Protocol } from "pmtiles";

// Runs once, when the first map module is imported.
setWorkerUrl(workerUrl);

// Teach MapLibre to read "pmtiles://" URLs: it fetches only the byte ranges
// of the single local .pmtiles file that the current view needs.
addProtocol("pmtiles", new Protocol().tile);
