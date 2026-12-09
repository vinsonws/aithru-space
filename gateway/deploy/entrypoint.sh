#!/bin/sh
set -eu

port=${GATEWAY_HTTP_PORT:-18088}
host=${GATEWAY_LAN_HOST:?set the Gateway LAN IP or hostname}
set -- -routes "${GATEWAY_ROUTES_FILE:-/etc/aithru-gateway/routes.yaml}" -listen ":$port" -site "$host:$port=platform"
if [ "$port" = 80 ]; then
  set -- "$@" -site "$host=platform" -status-host localhost
else
  set -- "$@" -status-host "localhost:$port"
fi

if [ -n "${GATEWAY_CLOUD_ORG:-}${GATEWAY_CLOUD_ID:-}" ]; then
  : "${GATEWAY_CLOUD_ORG:?set the registered Cloud organization}"
  : "${GATEWAY_CLOUD_ID:?set the approved Gateway identifier}"
  state=${GATEWAY_STATE_DIR:-/var/lib/aithru-gateway}
  wss=${GATEWAY_CLOUD_WSS:-space.ailink.work:443}
  set -- "$@" -wss "$wss" -cloud-url "${GATEWAY_CLOUD_URL:-https://${wss%:443}}" \
    -org "$GATEWAY_CLOUD_ORG" -gateway-id "$GATEWAY_CLOUD_ID" -identity-file "$state/identity.json"
  if [ -s "$state/registration-code" ]; then
    set -- "$@" -registration-code-file "$state/registration-code"
  elif [ ! -s "$state/identity.json" ] && [ ! -s "$state/identity.json.pending" ]; then
    echo "Missing Cloud registration-code or saved identity in $state" >&2
    exit 1
  fi
  if [ -f "$state/ca.pem" ]; then set -- "$@" -ca "$state/ca.pem"; fi
fi

exec space-gateway "$@"
