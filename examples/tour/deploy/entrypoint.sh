#!/bin/bash
# One entrypoint for every role of the tour image. ROLE is required: api,
# coordinator, compute, shard, seed or producer. The environment carries the
# settings.
set -euo pipefail

case "${ROLE:?ROLE env var is required}" in
  seed)
    exec weft-seed --api="${API_URL:-http://api:8080}" --tokens-out="${TOKENS_FILE:-/run/loom/tokens.env}"
    ;;
  producer)
    exec /usr/local/bin/producer-entrypoint.sh
    ;;
  coordinator)
    ARGS=(--port="${COORDINATOR_PORT:-9020}" --health-port="${COORDINATOR_HEALTH_PORT:-9021}")
    [ -n "${COORDINATOR_LOCAL_ADDR:-}" ] && ARGS+=(--local-addr="$COORDINATOR_LOCAL_ADDR")
    [ -n "${DB_DSN:-}" ]                 && ARGS+=(--db-dsn="$DB_DSN")
    [ -n "${COMPUTE_ADDR:-}" ]           && ARGS+=(--compute="$COMPUTE_ADDR")
    [ -n "${SHARE_URL_BASE:-}" ]         && ARGS+=(--share-url-base="$SHARE_URL_BASE")
    exec weft-coordinator "${ARGS[@]}"
    ;;

  shard)
    ARGS=(--grpc-port="${SHARD_GRPC_PORT:-9000}" --http-port="${SHARD_HTTP_PORT:-9001}" --data-dir="${SHARD_DATA_DIR:-/opt/app/data}")
    [ -n "${COORDINATOR_ADDR:-}" ]   && ARGS+=(--coordinator-addr="$COORDINATOR_ADDR")
    [ -n "${HEARTBEAT_INTERVAL:-}" ] && ARGS+=(--heartbeat-interval="$HEARTBEAT_INTERVAL")
    exec weft-shard "${ARGS[@]}"
    ;;

  compute)
    # Compute reads archives in-process with DuckDB.
    ARGS=(--port="${COMPUTE_PORT:-9010}")
    [ -n "${ARCHIVE_READER:-}" ] && ARGS+=(--archive-reader-default="$ARCHIVE_READER")
    exec weft-compute "${ARGS[@]}"
    ;;

  api)
    ARGS=(--port="${API_PORT:-8080}")
    [ -n "${COORDINATOR_ADDR:-}" ] && ARGS+=(--coordinator="$COORDINATOR_ADDR")
    [ -n "${DB_DSN:-}" ]           && ARGS+=(--db-dsn="$DB_DSN")
    [ -n "${BASE_URL:-}" ]         && ARGS+=(--base-url="$BASE_URL")
    [ -n "${API_BASE_URL:-}" ]     && ARGS+=(--api-base-url="$API_BASE_URL")
    exec weft-api "${ARGS[@]}"
    ;;

  *)
    echo "Unknown ROLE: $ROLE" >&2
    exit 1
    ;;
esac
