#!/usr/bin/env bash
set -euo pipefail

workspace="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
temporary="$(mktemp -d "${TMPDIR:-/tmp}/chamber-smoke.XXXXXX")"
port="${BENZHI_SMOKE_PORT:-18080}"
pid=""

cleanup() {
  if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  find "$temporary" -type f -delete 2>/dev/null || true
  rmdir "$temporary" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

cd "$workspace"
go build -o "$temporary/chamber" ./cmd/server

start_server() {
  DATABASE_PATH="$temporary/chamber.db" ADDR="127.0.0.1:$port" \
    "$temporary/chamber" >"$temporary/server.log" 2>&1 &
  pid=$!
  for _ in {1..50}; do
    if ! kill -0 "$pid" 2>/dev/null; then
      sed -n '1,120p' "$temporary/server.log" >&2
      return 1
    fi
    if response="$(curl --silent --show-error --fail "http://127.0.0.1:$port/healthz" 2>/dev/null)"; then
      [[ "$response" == *'"status":"ok"'* ]] && return 0
    fi
    sleep 0.1
  done
  echo "service did not become healthy" >&2
  return 1
}

start_server
created="$(curl --silent --show-error --fail \
  -H 'Content-Type: application/json' \
  -d '{"id":"smoke-batch","material_category":"线装古籍","load_count":2,"recipe_version":"archive-paper-v1","calibration_versions":{"pressure":"identity-v1","temperature":"identity-v1","humidity":"identity-v1","concentration":"identity-v1","pump":"identity-v1"}}' \
  "http://127.0.0.1:$port/api/v1/batches")"
[[ "$created" == *'"id":"smoke-batch"'* ]]
[[ "$created" == *'"stage":"precheck"'* ]]

kill "$pid"
wait "$pid"
pid=""

start_server
recovered="$(curl --silent --show-error --fail "http://127.0.0.1:$port/api/v1/batches/smoke-batch")"
[[ "$recovered" == *'"id":"smoke-batch"'* ]]
[[ "$recovered" == *'"frozen":true'* ]]

echo "smoke passed: HTTP API recovered smoke-batch from SQLite after restart"
