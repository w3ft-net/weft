#!/bin/bash
# The tour image's entrypoint: the tour's own roles here, the single-machine
# stack's (api, coordinator, compute, shard) in its entrypoint.
set -euo pipefail

case "${ROLE:?ROLE env var is required}" in
  seed)
    exec weft-seed --api="${API_URL:-http://api:8080}" --tokens-out="${TOKENS_FILE:-/run/loom/tokens.env}"
    ;;
  producer)
    exec /usr/local/bin/producer-entrypoint.sh
    ;;
  *)
    exec /usr/local/bin/stack-entrypoint.sh
    ;;
esac
