#!/bin/sh
set -eu

usage() {
  cat <<'HELP'
Usage: ./gateway/scripts/run.sh dev [gateway flags] [name=http(s)://upstream ...]
       ./gateway/scripts/run.sh up|down
  up     Build the release image and start Gateway with Docker Compose.
  down   Stop the Gateway Compose deployment.
  Setup: copy gateway/deploy/compose/.env.example to .env in the same directory.
  To enroll, set GATEWAY_CLOUD_URL to an HTTPS origin. Put the one-time code
  in state/registration-code (0600) and keep state/ for future starts.
  GATEWAY_COMPOSE_ENV_FILE selects another environment file.

Development:
  Register a fresh Gateway with the local development Cloud on each start.
  Try QUIC, TCP + TLS, then WSS. Use -transport quic|tcp|wss to pin one.
  SPACE_DEV_PORT and SPACE_DEV_DIR select the Cloud port and certificate directory.
  Default health URL: http://localhost/api/health
  Set GATEWAY_PLATFORM_WEB_URL to the Platform Web address (empty for registration only).
  Gateway home: http://<Gateway-IP>/
  Gateway login: http://<Gateway-IP>/space/login
  SPACE_GATEWAY_DEV_PORT overrides the port.
  Cloud code defaults to the local Platform slug, or devorg without a workspace.
  Gateway login: ./gateway/scripts/run.sh dev -org east platform=http://127.0.0.1:18080
  Example: ./gateway/scripts/run.sh dev -site echo.localhost=echo echo=http://127.0.0.1:8080
HELP
}

gateway_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
case ${1:-dev} in
  up|down)
    if [ "$#" -ne 1 ]; then usage >&2; exit 2; fi
    compose_dir="$gateway_dir/deploy/compose"
    env_file=${GATEWAY_COMPOSE_ENV_FILE:-$compose_dir/.env}
    if [ ! -f "$env_file" ]; then
      echo "Missing Compose environment: $env_file (see $compose_dir/.env.example)" >&2
      exit 1
    fi
    if ! command -v docker >/dev/null || ! docker compose version >/dev/null; then
      echo "Gateway deployment requires Docker with the Compose plugin." >&2
      exit 1
    fi
    GATEWAY_GIT_TAG=$(git -C "$gateway_dir" rev-parse --short=12 HEAD 2>/dev/null || echo latest)
    export GATEWAY_GIT_TAG
    management=false
    if docker network inspect aithru-space-management --format '{{.Internal}}' 2>/dev/null | grep -qx true; then
      management=true
    else
      echo "Management network unavailable or not internal. Starting without the management listener." >&2
    fi
    compose() {
      if [ "$management" = true ]; then set -- -f "$compose_dir/docker-compose.management.yml" "$@"; fi
      docker compose --env-file "$env_file" -f "$compose_dir/docker-compose.yml" "$@"
    }
    if [ "$1" = down ]; then compose down; exit; fi
    compose config --quiet
    compose up --build -d --force-recreate --wait --wait-timeout 60
    compose ps
    echo "Gateway LAN health check passed. Check Cloud organization status separately for tunnel availability."
    exit ;;

  dev) if [ "$#" -gt 0 ]; then shift; fi ;;
  help|-h|--help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac

SPACE_DEV_DIR=${SPACE_DEV_DIR:-.cache/space-dev}
case $SPACE_DEV_DIR in
  /*) ;;
  *) SPACE_DEV_DIR="$gateway_dir/../$SPACE_DEV_DIR" ;;
esac
export SPACE_DEV_DIR
mkdir -p "$gateway_dir/.cache"
printf '%s [Gateway dev] Building Gateway for development...\n' "$(date '+%Y/%m/%d %H:%M:%S')" >&2
trap 'echo "[Gateway dev] Received Ctrl-C. Startup canceled." >&2; exit 130' INT
trap 'echo "[Gateway dev] Received SIGTERM. Startup canceled." >&2; exit 143' TERM
go -C "$gateway_dir" build -tags space_dev -o "$gateway_dir/.cache/space-gateway-dev" .
export GATEWAY_PLATFORM_WEB_URL="${GATEWAY_PLATFORM_WEB_URL-http://192.168.1.26:8090}"
exec "$gateway_dir/.cache/space-gateway-dev" "$@"
