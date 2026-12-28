#!/bin/sh
set -eu

cancel=${GATEWAY_CANCEL_ROTATION:-}
if [ "$#" -gt 0 ]; then
  if [ "$#" != 2 ] || [ "$1" != "-cancel-rotation" ] || [ -z "$2" ]; then
    echo "Expected -cancel-rotation <candidate-id>" >&2
    exit 2
  fi
  cancel=$2
fi
port=${GATEWAY_HTTP_PORT:-80}
set -- -listen 0.0.0.0:18088 -status-host localhost:18088 -published-ip -published-port "$port"

if [ -n "${GATEWAY_LAN_HOST:-}" ]; then
  set -- "$@" -site "$GATEWAY_LAN_HOST:$port=platform"
  if [ "$port" = 80 ]; then set -- "$@" -site "$GATEWAY_LAN_HOST=platform"; fi
fi

if [ -n "${GATEWAY_CLOUD_ORG:-}${GATEWAY_CLOUD_ID:-}" ]; then
  : "${GATEWAY_CLOUD_ORG:?set the registered Cloud organization}"
  : "${GATEWAY_CLOUD_ID:?set the approved Gateway identifier}"
  state=${GATEWAY_STATE_DIR:-/var/lib/aithru-gateway}
  wss=${GATEWAY_CLOUD_WSS:-space.ailink.work:443}
  set -- "$@" -wss "$wss" -cloud-url "${GATEWAY_CLOUD_URL:-https://${wss%:443}}" \
    -org "$GATEWAY_CLOUD_ORG" -gateway-id "$GATEWAY_CLOUD_ID" -identity-file "$state/identity.json"
  if [ -n "$cancel" ]; then set -- "$@" -cancel-rotation "$cancel"; fi
  if [ -n "${GATEWAY_CLOUD_QUIC:-}" ]; then set -- "$@" -quic "$GATEWAY_CLOUD_QUIC"; fi
  if [ -n "${GATEWAY_CLOUD_TCP:-}" ]; then set -- "$@" -tcp "$GATEWAY_CLOUD_TCP"; fi
  if [ -s "$state/registration-code" ]; then
    set -- "$@" -registration-code-file "$state/registration-code"
  elif [ ! -s "$state/identity.json" ] && [ ! -s "$state/identity.json.pending" ]; then
    echo "Missing Cloud registration-code or saved identity in $state" >&2
    echo "Starting LAN without Cloud" >&2
  fi
  if [ -f "$state/ca.pem" ]; then set -- "$@" -ca "$state/ca.pem"; fi
fi

exec space-gateway "$@"
