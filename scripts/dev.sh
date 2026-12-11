#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ ! -f package-lock.json || ! -f node_modules/next/dist/bin/next ]]; then
  printf '%s\n' 'Install the Web dependencies with npm install before running make dev.' >&2
  exit 1
fi

make build-go
make deps-up

pids=()
roles=()

cleanup() {
  if [[ -n "${pids[0]:-}" ]]; then
    kill "${pids[@]}" 2>/dev/null || true
    wait "${pids[@]}" 2>/dev/null || true
  fi
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

.local/bin/qiong-api &
pids+=("$!")
roles+=("Go API")

.local/bin/qiong-worker &
pids+=("$!")
roles+=("Go worker")

node node_modules/next/dist/bin/next dev apps/web --hostname 127.0.0.1 --port "${QIONG_WEB_PORT:-3000}" &
pids+=("$!")
roles+=("Community Web")

while true; do
  for index in "${!pids[@]}"; do
    if ! kill -0 "${pids[index]}" 2>/dev/null; then
      status=0
      wait "${pids[index]}" || status=$?
      printf '%s stopped (exit %s).\n' "${roles[index]}" "$status" >&2
      if (( status == 0 )); then
        exit 1
      fi
      exit "$status"
    fi
  done
  sleep 1
done
