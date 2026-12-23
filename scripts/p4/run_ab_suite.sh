#!/usr/bin/env bash
# P4-04: the batch-8 A/B suite, strictly sequential (one isolated project at a
# time), ABBA order for scenario A to limit drift. Each run refuses to start
# while the Docker engine is unhealthy, and the suite pauses between runs.
# usage: scripts/p4/run_ab_suite.sh <outdir>
set -uo pipefail
cd "$(dirname "$0")/../.."
out="$1"; mkdir -p "$out"
A="--riders 100 --orders 200 --duration 120s --delivery-duration 30s --drain-timeout 180s"
B="--riders 100 --orders 300 --duration 120s --delivery-duration 10s --drain-timeout 180s"
C="--riders 100 --orders 300 --duration 120s --no-delivery --accept-rate 1 --decline-rate 0 --timeout-rate 0"
run() { # name surge rl flags...
  local n="$1"; shift
  echo "$(date -u +%T) start $n" | tee -a "$out/suite.log"
  scripts/p4/run_ab.sh "$n" "$out/$n" "$@" >>"$out/suite.log" 2>&1
  local rc=$?
  echo "$(date -u +%T) end $n exit=$rc" | tee -a "$out/suite.log"
  if [ "$rc" -ne 0 ]; then echo "suite stopped: $n failed (exit $rc)" | tee -a "$out/suite.log"; exit "$rc"; fi
  docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' >"$out/$n/host-after.txt" 2>&1
  sleep 20
}
run a-s1-off false false --seed 20261226 $A
run a-s1-on  true  false --seed 20261226 $A
run a-s2-on  true  false --seed 20261326 $A
run a-s2-off false false --seed 20261326 $A
run c-s1-off false false --seed 20261228 $C
run c-s1-on  true  false --seed 20261228 $C
run b-s1-off false false --seed 20261227 $B
run b-s1-both true true  --seed 20261227 $B
echo "$(date -u +%T) suite done" | tee -a "$out/suite.log"
