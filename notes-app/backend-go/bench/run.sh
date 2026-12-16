#!/usr/bin/env bash
# Checks that both APIs answer the same, then load tests a fresh container of each, one after the other.
# The running api, api-go, and postgres containers are left alone. See ../README.md.
set -euo pipefail

bench_dir=$(cd "$(dirname "$0")" && pwd)
app_dir=$(cd "$bench_dir/../.." && pwd)
rounds=${ROUNDS:-2}
measure=${MEASURE:-8s}
warm_up=${WARM_UP:-10s}
scenarios=(health list get list-200 write-cycle login)
work=$(mktemp -d)
results=${RESULTS:-$bench_dir/results/$(date +%Y%m%d-%H%M%S).csv}
mkdir -p "$(dirname "$results")"

compose() {
  docker compose -f "$app_dir/docker-compose.yml" -f "$bench_dir/compose.bench.yml" --profile go "$@"
}

# Runs the bench tool inside the Compose network, on the CPUs the APIs do not use.
bench() {
  docker run --rm --network "$network" --cpuset-cpus 2,3 -v "$work:/work" \
    -e NOTESMD_USERNAME -e NOTESMD_PASSWORD alpine:3.24 /work/bench "$@"
}

stop_bench_container() { docker rm -f "notes-bench-$1" >/dev/null 2>&1 || true; }

finish() {
  stop_bench_container java
  stop_bench_container go
  bench cleanup -target http://api:8080 || echo "Could not delete the bench-throwaway account." >&2
  rm -f "$work/state.json" "$work/bench"
  rmdir "$work"
}

cpu_microseconds() { docker exec "$1" awk '/^usage_usec/ {print $2}' /sys/fs/cgroup/cpu.stat; }

memory_mib() {
  docker exec "$1" sh -c 'cat /sys/fs/cgroup/memory.current /sys/fs/cgroup/memory.stat' |
    awk 'NR == 1 {total = $1} /^inactive_file/ {cache = $2} END {printf "%.1f", (total - cache) / 1048576}'
}

# Starts a fresh container and records how long it took to answer its first health check.
start_bench_container() {
  local name=$1 service=$2 container=notes-bench-$1 healthy_at started_at
  bench wait -target "http://$container:8080" >"$work/healthy_at" &
  local waiter=$!
  compose run -d --no-deps -e JAVA_TOOL_OPTIONS --name "$container" "$service" >/dev/null 2>&1
  wait "$waiter"
  healthy_at=$(cat "$work/healthy_at")
  rm -f "$work/healthy_at"
  started_at=$(docker inspect -f '{{.State.StartedAt}}' "$container")
  started_at=$(python3 -c 'import datetime as d,sys; print(int(d.datetime.fromisoformat(sys.argv[1][:26] + "+00:00").timestamp() * 1000))' "$started_at")
  echo "$round,$name,startup_ms,,$((healthy_at - started_at)),,,,,," >>"$results"
  sleep 5
  echo "$round,$name,idle_memory_mib,,$(memory_mib "$container"),,,,,," >>"$results"
}

# Adds one line: requests per second, latency, CPU cores used, and CPU time per request.
measure_scenario() {
  local name=$1 label=$2 scenario=$3 concurrency=$4 duration=$5 container=notes-bench-$1 before after result
  before=$(cpu_microseconds "$container")
  result=$(bench load -target "http://$container:8080" -scenario "$scenario" -concurrency "$concurrency" -duration "$duration")
  after=$(cpu_microseconds "$container")
  python3 - "$round" "$name" "$label" "$concurrency" "$((after - before))" "$result" >>"$results" <<'PY'
import json, sys
round_, name, label, concurrency, cpu_us, result = sys.argv[1:]
r = json.loads(result)
cpu_us = int(cpu_us)
print(round_, name, label, concurrency, round(r["rps"], 1), r["p50"], r["p95"], r["p99"], r["errors"],
      round(cpu_us / 1e6 / r["seconds"], 2), round(cpu_us / r["requests"], 1), sep=",")
PY
}

test_api() {
  local name=$1 service=$2 scenario
  stop_bench_container "$name"
  start_bench_container "$name" "$service"
  measure_scenario "$name" list-just-started list 1 3s
  for scenario in "${scenarios[@]}"; do
    bench load -target "http://notes-bench-$name:8080" -scenario "$scenario" -concurrency 32 -duration "$warm_up" >/dev/null
  done
  for scenario in "${scenarios[@]}"; do
    measure_scenario "$name" "$scenario" "$scenario" 1 "$measure"
    measure_scenario "$name" "$scenario" "$scenario" 32 "$measure"
  done
  echo "$round,$name,loaded_memory_mib,,$(memory_mib "notes-bench-$name"),,,,,," >>"$results"
  stop_bench_container "$name"
}

if [ -z "${NOTESMD_USERNAME:-}" ]; then read -rp "NotesMD username: " NOTESMD_USERNAME; fi
if [ -z "${NOTESMD_PASSWORD:-}" ]; then read -rsp "NotesMD password: " NOTESMD_PASSWORD; echo; fi
export NOTESMD_USERNAME NOTESMD_PASSWORD

network=$(docker inspect -f '{{range $name, $_ := .NetworkSettings.Networks}}{{$name}}{{end}}' notes-app-api)
architecture=$(docker version -f '{{.Server.Arch}}')
(cd "$bench_dir" && CGO_ENABLED=0 GOOS=linux GOARCH="$architecture" go build -o "$work/bench" .)
trap finish EXIT

bench prepare -target http://api:8080
bench parity -java http://api:8080 -go http://api-go:8080
[ "${PARITY_ONLY:-}" = "" ] || exit 0

echo "round,api,measure,connections,value_or_rps,p50_ms,p95_ms,p99_ms,errors,cpu_cores,cpu_us_per_request" >"$results"
for round in $(seq "$rounds"); do
  echo "Round $round of $rounds"
  test_api java api
  test_api go api-go
done
echo "Results: $results"
