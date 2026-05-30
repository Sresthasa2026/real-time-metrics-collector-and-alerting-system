#!/bin/sh
# entrypoint.sh — start Rust collector and pipe its NDJSON output directly
# into the Go alerting engine. Both processes share the same PID namespace;
# the shell waits for both and exits on the first failure.

set -eu

COLLECT_INTERVAL_MS="${COLLECT_INTERVAL_MS:-1000}"
COLLECT_DURATION_SECS="${COLLECT_DURATION_SECS:-0}"
SERVICE_NAME="${SERVICE_NAME:-api-server}"
LISTEN_ADDR="${LISTEN_ADDR:-:8080}"
LOG_LEVEL="${LOG_LEVEL:-info}"
NO_SYSTEM_METRICS="${NO_SYSTEM_METRICS:-}"
NO_APP_METRICS="${NO_APP_METRICS:-}"

# Build collector flags
COLLECTOR_FLAGS="--interval-ms ${COLLECT_INTERVAL_MS} --service ${SERVICE_NAME}"
[ "${COLLECT_DURATION_SECS:-0}" -gt 0 ] && COLLECTOR_FLAGS="$COLLECTOR_FLAGS --duration-secs ${COLLECT_DURATION_SECS}"
[ -n "${NO_SYSTEM_METRICS}" ] && COLLECTOR_FLAGS="$COLLECTOR_FLAGS --no-system"
[ -n "${NO_APP_METRICS}" ] && COLLECTOR_FLAGS="$COLLECTOR_FLAGS --no-app"

echo >&2 "{\"level\":\"info\",\"msg\":\"starting pipeline\",\"collector\":\"metrics-collector\",\"engine\":\"alerting-engine\",\"listen\":\"${LISTEN_ADDR}\"}"

# Pipe collector → engine
exec metrics-collector $COLLECTOR_FLAGS \
  | alerting-engine --addr "${LISTEN_ADDR}" --log-level "${LOG_LEVEL}"
