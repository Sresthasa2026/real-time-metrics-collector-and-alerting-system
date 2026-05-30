#!/usr/bin/env bash
# scripts/run-local.sh — Build and run the full pipeline locally without Docker.
# Prerequisites: cargo, go 1.22+

set -euo pipefail

INTERVAL_MS="${COLLECT_INTERVAL_MS:-1000}"
DURATION="${COLLECT_DURATION_SECS:-0}"
SERVICE="${SERVICE_NAME:-local-service}"
ADDR="${LISTEN_ADDR:-:8080}"

cd "$(dirname "$0")/.."

echo "▶ Building Rust collector..."
cargo build --release --manifest-path rust-collector/Cargo.toml 2>&1 | tail -3

echo "▶ Building Go alerting engine..."
(cd go-alerting && go build -o ../bin/alerting-engine ./cmd/alerting)

mkdir -p bin

echo "▶ Starting pipeline — dashboard at http://localhost${ADDR}"
echo "   Press Ctrl+C to stop."

FLAGS="--interval-ms ${INTERVAL_MS} --service ${SERVICE}"
[ "${DURATION}" -gt 0 ] && FLAGS="$FLAGS --duration-secs ${DURATION}"

./target/release/metrics-collector $FLAGS \
  | ./bin/alerting-engine --addr "${ADDR}"
