#!/bin/sh
set -eu

DB_PATH="${DB_PATH:-/data/recipelab.db}"
export DB_PATH

mkdir -p "$(dirname "$DB_PATH")"

if [ -z "${LITESTREAM_REPLICA_URL:-}" ] && [ -n "${AZURE_STORAGE_ACCOUNT:-}" ]; then
  LITESTREAM_REPLICA_URL="abs://${AZURE_STORAGE_ACCOUNT}@${AZURE_LITESTREAM_CONTAINER:-litestream}/recipelab.db"
  export LITESTREAM_REPLICA_URL
fi

if [ -n "${LITESTREAM_REPLICA_URL:-}" ]; then
  litestream restore -if-db-not-exists -if-replica-exists -config /etc/litestream.yml "$DB_PATH"
  exec litestream replicate -config /etc/litestream.yml -exec /usr/local/bin/recipelab
fi

exec /usr/local/bin/recipelab
