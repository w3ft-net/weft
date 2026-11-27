#!/bin/bash
# The Loom producer: loom-producer writes /var/log/loom/<app>-<env>.log for all six
# streams, and one weftd per env forwards that env's three apps under the env-bound
# agent token the seed minted into $TOKENS_FILE.
#
# The last weftd is exec'd so it is PID 1 and `docker stop` gets a clean shutdown;
# the producer and the other forwarder are torn down with it.
set -euo pipefail

TOKENS_FILE="${TOKENS_FILE:-/run/loom/tokens.env}"
COORDINATOR_ADDR="${COORDINATOR_ADDR:-coordinator:9020}"

echo "producer: waiting for ${TOKENS_FILE}"
until [ -s "${TOKENS_FILE}" ]; do sleep 2; done
set -a
# shellcheck disable=SC1090
. "${TOKENS_FILE}"
set +a
: "${LOOM_PROD_TOKEN:?LOOM_PROD_TOKEN missing from ${TOKENS_FILE}}"
: "${LOOM_SAND_TOKEN:?LOOM_SAND_TOKEN missing from ${TOKENS_FILE}}"

mkdir -p /var/log/loom

render_weftd_config() {
  local env="$1" token="$2"
  mkdir -p "/etc/weftd-loom-${env}"
  cat > "/etc/weftd-loom-${env}/config.yaml" <<YAML
endpoint: "${COORDINATOR_ADDR}"
tls: false # the tour's coordinator serves plaintext
token: ${token}
deployment: loom-producer
auto_update: false
metrics:
  interval: 10s
sources:
  - service: api
    path: /var/log/loom/api-${env}.log
  - service: worker
    path: /var/log/loom/worker-${env}.log
  - service: edge
    path: /var/log/loom/edge-${env}.log
YAML
  # Files must exist before weftd opens them.
  touch "/var/log/loom/api-${env}.log" "/var/log/loom/worker-${env}.log" "/var/log/loom/edge-${env}.log"
}

render_weftd_config prod "${LOOM_PROD_TOKEN}"
render_weftd_config sand "${LOOM_SAND_TOKEN}"

pids=()
cleanup() {
  for pid in "${pids[@]}"; do
    kill -TERM "${pid}" 2>/dev/null || true
  done
}
trap cleanup TERM INT EXIT

loom-producer --config /etc/loom-producer/streams.yaml &
pids+=($!)

# weftd prefers WEFTD_TOKEN from the environment over config.yaml's token.
WEFTD_TOKEN="${LOOM_SAND_TOKEN}" weftd --config /etc/weftd-loom-sand/config.yaml &
pids+=($!)

WEFTD_TOKEN="${LOOM_PROD_TOKEN}" exec weftd --config /etc/weftd-loom-prod/config.yaml
