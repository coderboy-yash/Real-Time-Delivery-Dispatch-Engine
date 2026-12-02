#!/usr/bin/env bash
# Proves our Valhalla works on real Bengaluru roads:
#   1. a route MG Road -> Koramangala,
#   2. a 2 riders x 2 pickups travel-time matrix (what dispatch will use).
#
# Usage: scripts/check-valhalla.sh [valhalla_url]   (default http://localhost:8012)

set -euo pipefail
URL="${1:-http://localhost:8012}"

echo "==> Route: MG Road -> Koramangala"
curl -fsS "$URL/route" -H 'Content-Type: application/json' -d '{
  "locations": [
    {"lat": 12.9756, "lon": 77.6050},
    {"lat": 12.9352, "lon": 77.6245}
  ],
  "costing": "motorcycle",
  "units": "kilometers"
}' | python3 -c '
import json, sys
s = json.load(sys.stdin)["trip"]["summary"]
km, minutes = s["length"], s["time"] / 60
print(f"    {km:.1f} km, {minutes:.1f} min")
'

echo "==> Matrix: 2 riders x 2 pickups (seconds)"
curl -fsS "$URL/sources_to_targets" -H 'Content-Type: application/json' -d '{
  "sources": [
    {"lat": 12.9784, "lon": 77.6408},
    {"lat": 12.9698, "lon": 77.7500}
  ],
  "targets": [
    {"lat": 12.9352, "lon": 77.6245},
    {"lat": 12.9756, "lon": 77.6050}
  ],
  "costing": "motorcycle"
}' | python3 -c '
import json, sys
names_src = ["Indiranagar", "Whitefield "]
names_dst = ["Koramangala", "MG Road"]
m = json.load(sys.stdin)["sources_to_targets"]
for i, row in enumerate(m):
    cells = ", ".join(names_dst[j] + " " + str(c["time"]) + "s" for j, c in enumerate(row))
    print(f"    {names_src[i]} -> {cells}")
'
echo "==> Valhalla OK"
