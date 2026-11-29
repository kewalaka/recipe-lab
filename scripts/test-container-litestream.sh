#!/usr/bin/env bash
set -euo pipefail

IMAGE_TAG="${IMAGE_TAG:-recipelab:local-test}"
CONTAINER_1="recipelab-drill-1-$$"
CONTAINER_2="recipelab-drill-2-$$"
REPLICA_VOL="recipelab-drill-replica-$$"

cleanup() {
  docker rm -f "$CONTAINER_1" "$CONTAINER_2" >/dev/null 2>&1 || true
  docker volume rm -f "$REPLICA_VOL" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker volume create "$REPLICA_VOL" >/dev/null
docker run --rm -v "${REPLICA_VOL}:/replica" alpine:3.21 chmod 777 /replica

echo "==> Building container image ($IMAGE_TAG)..."
docker build -t "$IMAGE_TAG" .

echo "==> Verifying CGO_ENABLED=0 static binary and embedded Litestream..."
docker run --rm --entrypoint /bin/sh "$IMAGE_TAG" -c '
  litestream version
  ! ldd /usr/local/bin/recipelab 2>&1 | grep -q "libc\.musl\|libsqlite"
'

wait_healthy() {
  local port="$1"
  for _ in $(seq 1 30); do
    if curl -sf "http://127.0.0.1:${port}/healthz" >/dev/null; then
      return 0
    fi
    sleep 0.5
  done
  echo "ERROR: container on port ${port} failed to become healthy" >&2
  return 1
}

echo "==> Starting container 1 (empty DB + empty file:// replica)..."
docker run -d --name "$CONTAINER_1" \
  -p 18081:8080 \
  -v "${REPLICA_VOL}:/replica" \
  -e APP_ENV=dev \
  -e ALLOWED_EMAILS=drill@example.com \
  -e DEV_USER_EMAIL=drill@example.com \
  -e LITESTREAM_REPLICA_URL=file:///replica/recipelab.db \
  "$IMAGE_TAG" >/dev/null

wait_healthy 18081
# Allow Litestream's 1s monitor interval to attach to the newly created SQLite file on first-ever boot.
sleep 1.5

echo "==> Verifying embedded SPA is served at /..."
curl -sf http://127.0.0.1:18081/ | grep -qi "<!doctype html>"

echo "==> Creating Recipe via POST /api/recipes..."
CREATED_JSON=$(curl -sf -X POST http://127.0.0.1:18081/api/recipes \
  -H "Content-Type: application/json" \
  -d '{"title":"Litestream Restore Drill Focaccia","servings":4}')
RECIPE_ID=$(printf '%s' "$CREATED_JSON" | sed -n 's/^{"id":"\([^"]*\)".*/\1/p')
if [[ -z "$RECIPE_ID" ]]; then
  echo "ERROR: failed to parse recipe ID from: $CREATED_JSON" >&2
  exit 1
fi
echo "    Created recipe ID: $RECIPE_ID"

echo "==> Sending SIGTERM immediately to container 1 (testing WAL flush on shutdown)..."
docker stop -t 15 "$CONTAINER_1" >/dev/null
docker rm "$CONTAINER_1" >/dev/null

echo "==> Starting fresh container 2 (empty ephemeral disk, restoring from replica)..."
docker run -d --name "$CONTAINER_2" \
  -p 18082:8080 \
  -v "${REPLICA_VOL}:/replica" \
  -e APP_ENV=dev \
  -e ALLOWED_EMAILS=drill@example.com \
  -e DEV_USER_EMAIL=drill@example.com \
  -e LITESTREAM_REPLICA_URL=file:///replica/recipelab.db \
  "$IMAGE_TAG" >/dev/null

wait_healthy 18082

echo "==> Reading Recipe back from container 2..."
FETCHED_JSON=$(curl -sf "http://127.0.0.1:18082/api/recipes/${RECIPE_ID}")
if ! printf '%s' "$FETCHED_JSON" | grep -q "Litestream Restore Drill Focaccia"; then
  echo "ERROR: restored recipe mismatch: $FETCHED_JSON" >&2
  exit 1
fi

echo "==> PASS: Litestream restore drill succeeded (write -> immediate SIGTERM -> cold-start read-back)."
