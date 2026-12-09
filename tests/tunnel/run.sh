#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go -C cloud build -o "$tmp/cloud" ./backend
go -C gateway build -o "$tmp/gateway" .
python3 tests/tunnel/integration.py "$tmp" "$@"
