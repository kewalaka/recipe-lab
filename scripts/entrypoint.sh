#!/bin/sh
set -eu

now_ms() {
  if [ -r /proc/uptime ]; then
    awk '{printf "%d\n", $1 * 1000}' /proc/uptime
  else
    date +%s | awk '{printf "%d\n", $1 * 1000}'
  fi
}

log_info() {
  ts="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  printf '{"time":"%s","level":"INFO","msg":"%s"%s}\n' "$ts" "$1" "${2:-}"
}

DB_PATH="${DB_PATH:-/data/recipelab.db}"
export DB_PATH

mkdir -p "$(dirname "$DB_PATH")"

if [ -z "${LITESTREAM_REPLICA_URL:-}" ] && [ -n "${AZURE_STORAGE_ACCOUNT:-}" ]; then
  LITESTREAM_REPLICA_URL="abs://${AZURE_STORAGE_ACCOUNT}@${AZURE_LITESTREAM_CONTAINER:-litestream}/recipelab.db"
  export LITESTREAM_REPLICA_URL
fi

if [ -n "${LITESTREAM_REPLICA_URL:-}" ]; then
  restore_start_ms="$(now_ms)"
  log_info "starting litestream restore" ",\"db_path\":\"$DB_PATH\""
  litestream restore -if-db-not-exists -if-replica-exists -config /etc/litestream.yml "$DB_PATH"
  restore_end_ms="$(now_ms)"
  restore_ms=$((restore_end_ms - restore_start_ms))
  log_info "litestream restore complete" ",\"db_path\":\"$DB_PATH\",\"restore_ms\":$restore_ms"
  exec litestream replicate -config /etc/litestream.yml -exec /usr/local/bin/recipelab
fi

exec /usr/local/bin/recipelab
