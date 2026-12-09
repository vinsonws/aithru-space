#!/bin/sh
set -eu
gateway_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
mkdir -p "$gateway_dir/.cache"
go -C "$gateway_dir" build -o "$gateway_dir/.cache/space-gateway" .
exec "$gateway_dir/.cache/space-gateway" -routes "$gateway_dir/routes.yaml" "$@"
