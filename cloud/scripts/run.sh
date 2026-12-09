#!/bin/sh
# Start a private, socket-only PostgreSQL cluster and the HTTPS Cloud on loopback.
set -eu
usage() {
  echo "Usage: ./scripts/run.sh [dev|help]"
  echo "  dev   Start Cloud with a private development PostgreSQL (default)."
  echo "  Override the HTTPS port with SPACE_DEV_PORT and the data directory with SPACE_DEV_DIR."
}
if [ "$#" -gt 1 ]; then usage >&2; exit 2; fi
case ${1:-dev} in
  dev) ;;
  help|-h|--help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac
umask 077
cd "$(dirname "$0")/../.."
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
"$state/space-cloud" -wss "127.0.0.1:$port" -cert "$state/tls.crt" -key "$state/tls.key" &
cloudpid=$!
if wait "$cloudpid"; then status=0; else status=$?; fi
cloudpid=
log "Cloud process exited with status ${status}."
exit "$status"
