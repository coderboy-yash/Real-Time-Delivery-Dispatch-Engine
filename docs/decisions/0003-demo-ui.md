# 0003 — Demo UI: MapLibre, local map file, locked-down demo-api

Status: accepted · Phase 0

## Context

The backend's most important behaviour — riders moving, orders being
assigned, regions moving between dispatch instances when one crashes — is
invisible in logs. A demo UI makes it visible in a few minutes to anyone.

## Decisions

**1. MapLibre GL (WebGL) instead of Leaflet.**
Leaflet draws each marker as a page element; with thousands of riders moving
every second the page slows to a crawl. MapLibre draws on the GPU, so 10,000
points update smoothly.

**2. The background map is one local file (PMTiles).**
`scripts/build-basemap.sh` cuts Bengaluru out of Protomaps' free
OpenStreetMap build (~38 MB) and downloads the fonts and icons. The browser
reads the file with HTTP range requests — only the bytes for the visible area.
Result: the demo works offline, with no API keys and no usage limits from a
public tile server.

**3. The browser only talks to the UI dev server.**
Vite forwards `/ws` to the demo-api. No cross-origin setup, and the demo-api
is never exposed directly.

**4. demo-api refuses to run unless it is safe.**
In later phases it will kill and pause containers to demonstrate failures.
So it:
- starts only with `DEMO_MODE=true`,
- listens only on loopback (127.0.0.1 / ::1 / localhost) and refuses
  `0.0.0.0` or any other address,
- accepts WebSocket connections only from the UI's origin.

**5. Clean WebSocket shutdown.**
`http.Server.Shutdown` does not close long-lived WebSocket connections, so
each connection also watches a "server is shutting down" context and sends
close code 1001 ("going away"). The UI sees that and reconnects with
backoff (0.5 s, 1 s, 2 s … max 10 s).

Bug found by a test while building this: the WebSocket library closes the
connection immediately when the context of a *read* is cancelled. Giving the
background reader the shutdown context therefore cut connections without a
close frame. Fix: the reader watches only "client left"; shutdown cancels
the stream separately.

Second bug of the same family (Phase 2, again caught by the test): once the
stream also forwarded live snapshots, shutdown could cancel a context while
a *write* was in progress — and a cancelled write drops the connection too.
Final rule: no context that shutdown cancels is ever handed to a read or a
write. The loop checks for shutdown between writes, then sends the close
frame itself.

## Alternatives considered

- **Leaflet** — simpler, but too slow for thousands of moving points.
- **OpenStreetMap's public tile server** — needs internet and has a usage
  policy that discourages this kind of use.
- **Server-Sent Events instead of WebSocket** — fine for one-way updates,
  but the UI will later send commands (simulator controls, failure buttons).
