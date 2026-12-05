#!/usr/bin/env bash
# Builds Valhalla routing tiles for the project area from public
# OpenStreetMap data.
#
#   1. Download the regional OSM extract (see area.env) (cached).
#   2. Cut out just our city with osmium (smaller = faster builds, less RAM).
#   3. Generate a fresh Valhalla config with Valhalla's own defaults.
#   4. Build admin boundaries (country rules, e.g. India drives on the left).
#   5. Build routing tiles and pack them into one tar file for fast loading.
#
# Output goes to data/ (git-ignored). Re-run safely at any time.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=area.env
source "$ROOT/scripts/area.env"

OSM_DIR="$ROOT/data/osm"
VALHALLA_DIR="$ROOT/data/valhalla"
REGION_PBF="$OSM_DIR/region.osm.pbf"
AREA_PBF="$OSM_DIR/$AREA_NAME.osm.pbf"

mkdir -p "$OSM_DIR" "$VALHALLA_DIR"

# 1. Download (skip if we already have it).
if [[ ! -f "$REGION_PBF" ]]; then
  echo "==> Downloading OSM extract: $OSM_SOURCE_URL"
  curl --fail --location --progress-bar -o "$REGION_PBF.part" "$OSM_SOURCE_URL"
  mv "$REGION_PBF.part" "$REGION_PBF"
fi

# 2. Cut the city. complete_ways keeps roads that cross the box edge whole,
#    so routes near the boundary don't end in the middle of nowhere.
echo "==> Cutting $AREA_NAME ($AREA_BBOX)"
osmium extract --bbox "$AREA_BBOX" --strategy complete_ways \
  --overwrite -o "$AREA_PBF" "$REGION_PBF"

# 3–5. Run Valhalla's build tools inside the pinned image.
echo "==> Building Valhalla tiles (this takes a few minutes)"
rm -rf "$VALHALLA_DIR"/*
docker run --rm \
  --user "$(id -u):$(id -g)" \
  -v "$OSM_DIR:/data/osm:ro" \
  -v "$VALHALLA_DIR:/data/valhalla" \
  "$VALHALLA_IMAGE" \
  bash -euo pipefail -c "
    # Tile cache is PER WORKER THREAD. The default (1 GB each) let 4 threads
    # outgrow the 1 GB container and thrash; the whole Bengaluru tileset is
    # under 100 MB, so 128 MB per thread holds all of it.
    valhalla_build_config \
      --mjolnir-tile-dir /data/valhalla/tiles \
      --mjolnir-tile-extract /data/valhalla/tiles.tar \
      --mjolnir-admin /data/valhalla/admins.sqlite \
      --mjolnir-concurrency 4 \
      --mjolnir-max-cache-size 134217728 \
      > /data/valhalla/valhalla.json
    valhalla_build_admins -c /data/valhalla/valhalla.json /data/osm/$AREA_NAME.osm.pbf
    valhalla_build_tiles  -c /data/valhalla/valhalla.json /data/osm/$AREA_NAME.osm.pbf
    valhalla_build_extract -c /data/valhalla/valhalla.json -v
  "

echo "==> Done. Tiles: $(du -sh "$VALHALLA_DIR/tiles.tar" | cut -f1)"
