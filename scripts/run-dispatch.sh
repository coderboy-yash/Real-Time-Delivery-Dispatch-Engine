#!/usr/bin/env bash
# Runs one dispatch instance and restarts it whenever it exits — a tiny
# stand-in for a process supervisor (systemd, Kubernetes). Lets the console
# demo "kill an instance": its zones move to the others, then it comes back
# and rejoins.
#
# Usage: scripts/run-dispatch.sh <n>     (instance dispatch-<n>, metrics port 910(3+n))

set -u
n="${1:?usage: run-dispatch.sh <instance number>}"
id="dispatch-${n}"
port=$((9103 + n))
log="logs/${id}.log"

cd "$(dirname "$0")/.."
mkdir -p logs

while true; do
  DISPATCH_ID="${id}" METRICS_ADDR="127.0.0.1:${port}" bin/dispatch >> "${log}" 2>&1
  echo "{\"msg\":\"${id} exited (code $?); restarting in 15s\"}" >> "${log}"
  # Longer than Kafka's 10 s session timeout, so the console shows the
  # survivors taking the zones over first, then this instance rejoining.
  sleep 15
done
