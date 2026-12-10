#!/bin/sh
set -eu
gateway_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
mkdir -p "$gateway_dir/.cache"
go -C "$gateway_dir" build -o "$gateway_dir/.cache/space-gateway" .
export GATEWAY_PLATFORM_WEB_URL="${GATEWAY_PLATFORM_WEB_URL-http://192.168.1.26:8090}"
exec "$gateway_dir/.cache/space-gateway" "$@"
