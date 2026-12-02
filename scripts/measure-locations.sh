#!/usr/bin/env bash
# Measures the location pipeline at several fleet sizes (Phase 1, P1).
#
# Needs running: infrastructure (make up), gateway, location, simulator.
# For each fleet size it waits until every rider is online, then measures
# for WINDOW seconds:
#   - location updates/s accepted by the gateway
#   - updates/s processed by the location service
#   - worst Kafka consumer lag seen (location group)
#   - average batch time (decode + coalesce + Valkey + commit)
#   - CPU and memory of each part
#
# Usage: scripts/measure-locations.sh [sizes...]   (default: 200 600 1000; max 1000)

set -euo pipefail
cd "$(dirname "$0")/.."

if (($#)); then SIZES=("$@"); else SIZES=(200 600 1000); fi
WINDOW=${WINDOW:-60}
SIM=http://127.0.0.1:8091
GW=http://127.0.0.1:9101/metrics
LOC=http://127.0.0.1:9102/metrics

metric() { # metric <url> <name>  -> sum of all series of that metric
  curl -fsS "$1" | awk -v m="$2" '$1 ~ "^"m"({|$)" {s += $2} END {printf "%.0f", s}'
}
online() { docker compose exec -T valkey valkey-cli zcard riders:seen | tr -d '\r'; }
# Lag is read from a separate throwaway container on the same network:
# running the (Java) tool inside the Kafka container would add its CPU to
# Kafka's own numbers.
lag() {
  docker run --rm --network realtime-delivery-dispatch_default apache/kafka:4.1.0 \
    /opt/kafka/bin/kafka-consumer-groups.sh \
    --bootstrap-server kafka:9092 --describe --group location 2>/dev/null |
    awk '$6 ~ /^[0-9]+$/ {s += $6} END {print s + 0}'
}
proc() { # proc <name> -> "cpu% rssMB" of a running bin/<name>
  local pid; pid=$(pgrep -f "bin/$1$" | head -1)
  ps -o %cpu=,rss= -p "$pid" | awk '{printf "%.0f%% %.0fMB", $1, $2/1024}'
}
ctr() { # ctr <service> -> "cpu% mem"
  docker stats --no-stream --format '{{.CPUPerc}} {{.MemUsage}}' "realtime-delivery-dispatch-$1-1" |
    awk '{printf "%.0f%% %s", $1, $2}'
}

echo "Machine: $(sysctl -n machdep.cpu.brand_string), $(($(sysctl -n hw.memsize) / 1073741824)) GB RAM, $(sysctl -n hw.ncpu) cores"
echo "All services, Docker and the simulator run on this one machine."
echo
printf "| Riders | Gateway accepted/s | Location processed/s | Max lag | Avg batch | gateway | location | simulator | kafka | valkey |\n"
printf "|---|---|---|---|---|---|---|---|---|---|\n"

for n in "${SIZES[@]}"; do
  curl -fsS -X POST "$SIM/riders" -H 'Content-Type: application/json' -d "{\"count\": $n}" > /dev/null

  # Wait until the whole fleet is online (max 5 min), then 10 s to settle.
  for _ in $(seq 1 300); do
    [[ $(online) -ge $((n * 98 / 100)) ]] && break
    sleep 1
  done
  sleep 10

  gw0=$(metric $GW gateway_locations_accepted_total)
  loc0=$(metric $LOC location_records_consumed_total)
  bsum0=$(curl -fsS $LOC | awk '$1=="location_batch_seconds_sum"{print $2}')
  bcnt0=$(metric $LOC location_batch_seconds_count)

  maxlag=0
  end=$((SECONDS + WINDOW))
  while ((SECONDS < end)); do
    l=$(lag); ((l > maxlag)) && maxlag=$l
    sleep 5
  done

  gw1=$(metric $GW gateway_locations_accepted_total)
  loc1=$(metric $LOC location_records_consumed_total)
  bsum1=$(curl -fsS $LOC | awk '$1=="location_batch_seconds_sum"{print $2}')
  bcnt1=$(metric $LOC location_batch_seconds_count)

  avgbatch=$(python3 -c "c=$bcnt1-$bcnt0; print(f'{($bsum1-$bsum0)/c*1000:.1f} ms' if c else '-')")
  printf "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n" \
    "$n" $(((gw1 - gw0) / WINDOW)) $(((loc1 - loc0) / WINDOW)) "$maxlag" "$avgbatch" \
    "$(proc gateway)" "$(proc location)" "$(proc simulator)" "$(ctr kafka)" "$(ctr valkey)"
done
