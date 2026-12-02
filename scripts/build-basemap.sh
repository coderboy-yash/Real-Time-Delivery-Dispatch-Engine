#!/usr/bin/env bash
# Downloads everything the demo UI needs to draw the background map OFFLINE:
#
#   1. Map tiles: just our city, cut from Protomaps' latest free planet build
#      (OpenStreetMap data) into ONE local .pmtiles file.
#   2. Fonts (glyphs) for street and place labels.
#   3. Sprites (small map icons).
#
# After this, the UI never calls an external map service.
# Output: web/public/basemap/ (git-ignored). Re-run safely at any time.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=area.env
source "$ROOT/scripts/area.env"

OUT="$ROOT/web/public/basemap"
ASSETS="https://protomaps.github.io/basemaps-assets"
FONTS=("Noto Sans Regular" "Noto Sans Medium" "Noto Sans Italic")

mkdir -p "$OUT/fonts" "$OUT/sprites"

# 1. Tiles. Find the newest daily build, then copy only our bounding box.
#    pmtiles fetches just the byte ranges it needs, not the whole planet.
BUILD=$(curl -fsS https://build-metadata.protomaps.dev/builds.json |
  python3 -c 'import json,sys; print(json.load(sys.stdin)[-1]["key"])')
echo "==> Map tiles: $AREA_NAME from Protomaps build $BUILD"
pmtiles extract "https://build.protomaps.com/$BUILD" "$OUT/$AREA_NAME.pmtiles" \
  --bbox="$AREA_BBOX" --maxzoom=15

# 2. Fonts. Glyphs come in 256-character ranges; fetch them all so labels in
#    any script render offline. Missing ranges (404) are simply skipped.
echo "==> Fonts: ${FONTS[*]}"
for font in "${FONTS[@]}"; do
  mkdir -p "$OUT/fonts/$font"
  encoded=${font// /%20}
  for start in $(seq 0 256 65280); do
    range="$start-$((start + 255))"
    # NUL-separated pairs (url, file): font names contain spaces.
    printf '%s\0%s\0' "$ASSETS/fonts/$encoded/$range.pbf" "$OUT/fonts/$font/$range.pbf"
  done
done | xargs -0 -P 16 -n 2 sh -c 'curl -fsS -o "$1" "$0" 2>/dev/null || rm -f "$1"'

# 3. Sprites for the light, dark and black map themes (normal + high-DPI screens).
echo "==> Sprites"
for flavor in light dark black; do
  for f in "$flavor.json" "$flavor.png" "$flavor@2x.json" "$flavor@2x.png"; do
    curl -fsS -o "$OUT/sprites/$f" "$ASSETS/sprites/v4/$f"
  done
done

echo "==> Done: $(du -sh "$OUT" | cut -f1) in web/public/basemap"
