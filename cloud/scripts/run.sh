#!/bin/sh
# Production Compose deployment or the isolated, loopback-only development server.
set -eu
usage() {
  cat <<'HELP'
Usage: ./cloud/scripts/run.sh dev|up|down|help
  dev    Start development Cloud and a private PostgreSQL on loopback (default).
         SPACE_DEV_PORT and SPACE_DEV_DIR override the local port and data directory.
  up     Build and start production Cloud with Docker Compose, then wait for HTTPS.
  down   Stop the Cloud deployment and keep the PostgreSQL data volume.
  Setup: copy cloud/deploy/compose/.env.example to .env in that directory.
         Set the public HTTPS URL, first administrator password and database password.
         SPACE_DATABASE_URL selects an external PostgreSQL instead of the bundled one.
         Supply fullchain.pem and privkey.pem under tls/ or set CLOUD_TLS_DIR.
         CLOUD_COMPOSE_ENV_FILE selects another environment file.
HELP
}

cloud_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
if [ "$#" -gt 1 ]; then usage >&2; exit 2; fi
case ${1:-dev} in
  up|down)
    compose_dir="$cloud_dir/deploy/compose"
    env_file=${CLOUD_COMPOSE_ENV_FILE:-$compose_dir/.env}
    if [ ! -f "$env_file" ]; then
      echo "Missing Compose environment: $env_file (see $compose_dir/.env.example)" >&2
      exit 1
    fi
    if ! command -v docker >/dev/null || ! docker compose version >/dev/null; then
      echo "Cloud deployment requires Docker with the Compose plugin." >&2
      exit 1
    fi
    CLOUD_GIT_TAG=$(git -C "$cloud_dir" rev-parse --short=12 HEAD 2>/dev/null || echo latest)
    export CLOUD_GIT_TAG
    database=external
    compose() {
      if [ "$database" = bundled ]; then set -- -f "$compose_dir/docker-compose.postgres.yml" "$@"; fi
      docker compose --env-file "$env_file" -f "$compose_dir/docker-compose.yml" "$@"
    }
    # Let Compose resolve quoting and overrides. Never source the env file
    # or silently choose a new database if interpolation is unavailable.
    compose config --quiet
    database=$(compose config --environment | awk '
      /^SPACE_PUBLIC_URL=./ {valid=1}
      /^SPACE_DATABASE_URL=./ {external=1}
      END {if (valid) print external ? "external" : "bundled"}
    ')
    if [ -z "$database" ]; then
      echo "Cloud requires Docker Compose with config --environment support." >&2
      exit 1
    fi
    if [ "$1" = down ]; then compose down; exit; fi
    compose config --quiet
    tls_dir=$(compose config --environment | sed -n 's/^CLOUD_TLS_DIR=//p')
    tls_dir=${tls_dir:-./tls}
    case $tls_dir in /*) ;; *) tls_dir="$compose_dir/$tls_dir" ;; esac
    for pem in fullchain.pem privkey.pem; do
      if [ ! -s "$tls_dir/$pem" ]; then
        echo "Cloud requires a TLS certificate and key. Missing or empty: $tls_dir/$pem" >&2
        exit 1
      fi
    done
    echo "Starting Cloud with $database PostgreSQL."
    if ! compose up --build -d --wait --wait-timeout 90; then
      echo "Cloud startup failed. Check the certificate, database and first administrator settings." >&2
      compose ps --all >&2
      exit 1
    fi
    compose ps
    echo "Cloud HTTPS and database health check passed."
    exit ;;
  dev) ;;
  help|-h|--help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac
umask 077
cd "$cloud_dir/.."
state=${SPACE_DEV_DIR:-"$PWD/.cache/space-dev"}
port=${SPACE_DEV_PORT:-18443}
mkdir -p "$state"
state=$(cd "$state" && pwd)
log() {
  printf '%s [space dev] %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*" >&2
}
sock=
cloudpid=
cleanup() {
  status=$?
  trap - EXIT
  trap '' INT TERM
  if [ -n "$cloudpid" ]; then
    log "Stopping Cloud (PID ${cloudpid})..."
    kill "$cloudpid" 2>/dev/null || true
    wait "$cloudpid" 2>/dev/null || true
    log "Cloud stopped."
  fi
  if [ -n "$sock" ]; then
    # A different dev instance can already own this data directory.
    if [ "$(sed -n '5p' "$state/postgres/postmaster.pid" 2>/dev/null)" = "$sock" ]; then
      log "Stopping development PostgreSQL..."
      if "$pgbin/pg_ctl" -w -D "$state/postgres" -m fast stop >/dev/null; then
        log "PostgreSQL stopped. Data saved in $state/postgres"
      else
        log "Failed to stop PostgreSQL. See $state/postgres.log"
        status=1
      fi
    fi
    rmdir "$sock" || status=1
  fi
  log "Development script exited with status ${status}."
  exit "$status"
}
trap cleanup EXIT
trap 'printf "\n" >&2; log "Received Ctrl-C (SIGINT). Shutting down."; exit 0' INT
trap 'log "Received SIGTERM. Shutting down."; exit 0' TERM

log "Preparing development PostgreSQL in $state/postgres"
pgbin=$(python3 cloud/scripts/dev_postgres.py "$PWD/.cache/space-postgres" "$state/postgres")
sock=$(mktemp -d /tmp/space-pg.XXXXXXXX)
log "Starting development PostgreSQL. Log file: $state/postgres.log"
# Finish the short startup before the parent handles Ctrl-C and stops the cluster.
(trap '' INT TERM; exec "$pgbin/pg_ctl" -w -D "$state/postgres" -l "$state/postgres.log" \
  -o "-k $sock -c listen_addresses='' -p 5432 -c shared_buffers=16MB -c max_connections=32" start >/dev/null)
log "Development database space_test is ready."
export PGHOST="$sock" PGPORT=5432 PGUSER=space_dev
if [ ! -s "$state/tls.crt" ]; then
  log "Generating a development certificate for localhost..."
  cat >"$state/tls.cnf" <<'CERT'
[req]
prompt=no
distinguished_name=dn
x509_extensions=ext
[dn]
CN=localhost
[ext]
subjectAltName=DNS:localhost,IP:127.0.0.1
basicConstraints=critical,CA:TRUE
CERT
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -config "$state/tls.cnf" -keyout "$state/tls.key" -out "$state/tls.crt" 2>"$state/tls.log"
fi
log "Using development certificate $state/tls.crt"
export SPACE_PUBLIC_URL=${SPACE_PUBLIC_URL:-"https://localhost:$port"}
export SPACE_DATABASE_URL='dbname=space_test sslmode=disable'
log "Building Cloud for development..."
go -C cloud build -tags space_dev -o "$state/space-cloud" ./backend
log "Starting Cloud at https://localhost:$port/ (admin login: https://localhost:$port/admin/login)"
addr="127.0.0.1:$port"
"$state/space-cloud" -quic "$addr" -tcp "$addr" -wss "$addr" -cert "$state/tls.crt" -key "$state/tls.key" &
cloudpid=$!
if wait "$cloudpid"; then status=0; else status=$?; fi
cloudpid=
log "Cloud process exited with status ${status}."
exit "$status"
