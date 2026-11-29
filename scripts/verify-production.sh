#!/usr/bin/env bash
set -euo pipefail

# Load .env when present so values captured by scripts/setup-production.sh are available.
if [[ -f "${ENV_FILE:-.env}" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "${ENV_FILE:-.env}"
  set +a
fi

PUBLIC_BASE_URL="${PUBLIC_BASE_URL:-https://recipelab.eat}"
: "${ACA_ORIGIN:?ACA_ORIGIN is required (e.g. https://<app>.<env>.australiaeast.azurecontainerapps.io)}"
: "${AZURE_RESOURCE_GROUP:?AZURE_RESOURCE_GROUP is required}"
: "${ACA_APP_NAME:?ACA_APP_NAME is required}"

az_docker() {
  mkdir -p "$HOME/.azure"
  docker run --rm \
    -v "$HOME/.azure:/root/.azure" \
    mcr.microsoft.com/azure-cli:latest \
    az "$@"
}

echo "==> 1. Checking direct ACA Express FQDN rejects requests without X-Origin-Verify (expect 403)..."
DIRECT_CODE=$(curl -s -o /dev/null -w '%{http_code}' "${ACA_ORIGIN}/")
if [[ "$DIRECT_CODE" != "403" ]]; then
  echo "FAIL: expected 403 from ${ACA_ORIGIN}/, got ${DIRECT_CODE} (requires #19 edge security deployed)" >&2
  exit 1
fi
echo "    PASS: ${ACA_ORIGIN}/ returned 403"

echo "==> 2. Checking ${PUBLIC_BASE_URL}/healthz returns 200..."
HEALTH_CODE=$(curl -s -o /dev/null -w '%{http_code}' "${PUBLIC_BASE_URL}/healthz")
if [[ "$HEALTH_CODE" != "200" ]]; then
  echo "FAIL: expected 200 from ${PUBLIC_BASE_URL}/healthz, got ${HEALTH_CODE}" >&2
  exit 1
fi
echo "    PASS: ${PUBLIC_BASE_URL}/healthz returned 200"

echo "==> 3. Checking unauthenticated ${PUBLIC_BASE_URL}/api/* returns 401..."
API_UNAUTH_CODE=$(curl -s -o /dev/null -w '%{http_code}' "${PUBLIC_BASE_URL}/api/recipes/nonexistent")
if [[ "$API_UNAUTH_CODE" != "401" ]]; then
  echo "FAIL: expected 401 from unauthenticated ${PUBLIC_BASE_URL}/api/recipes/nonexistent, got ${API_UNAUTH_CODE}" >&2
  exit 1
fi
echo "    PASS: unauthenticated /api/* returned 401"

if [[ -z "${AGENT_API_TOKEN:-}" ]]; then
  echo "==> Skipping Litestream restore drill: AGENT_API_TOKEN is not set."
  exit 0
fi

echo "==> 4. Running production Litestream restore drill..."
DRILL_TITLE="Litestream Prod Drill $(date -u +%Y-%m-%dT%H:%M:%SZ)"
CREATED_JSON=$(curl -sf -X POST "${PUBLIC_BASE_URL}/api/recipes" \
  -H "Authorization: Bearer ${AGENT_API_TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"title\":\"${DRILL_TITLE}\",\"servings\":2}")

RECIPE_ID=$(printf '%s' "$CREATED_JSON" | sed -n 's/^{"id":"\([^"]*\)".*/\1/p')
if [[ -z "$RECIPE_ID" ]]; then
  echo "FAIL: could not extract recipe id from response: ${CREATED_JSON}" >&2
  exit 1
fi
echo "    Created Recipe ${RECIPE_ID} (${DRILL_TITLE})"

echo "==> 5. Restarting active ACA Express revision immediately (triggers SIGTERM WAL flush + cold start)..."
ACTIVE_REV=$(az_docker containerapp revision list \
  --name "$ACA_APP_NAME" \
  --resource-group "$AZURE_RESOURCE_GROUP" \
  --query "[?properties.active].name | [0]" \
  -o tsv)
if [[ -z "$ACTIVE_REV" ]]; then
  echo "FAIL: could not determine active revision for ${ACA_APP_NAME}" >&2
  exit 1
fi

az_docker containerapp revision restart \
  --name "$ACA_APP_NAME" \
  --resource-group "$AZURE_RESOURCE_GROUP" \
  --revision "$ACTIVE_REV" \
  -o none
echo "    Restarted revision ${ACTIVE_REV}; waiting for cold-start healthz..."

for _ in $(seq 1 60); do
  if [[ "$(curl -s -o /dev/null -w '%{http_code}' "${PUBLIC_BASE_URL}/healthz")" == "200" ]]; then
    break
  fi
  sleep 2
done

echo "==> 6. Reading Recipe ${RECIPE_ID} back after cold start..."
FETCHED_JSON=$(curl -sf "${PUBLIC_BASE_URL}/api/recipes/${RECIPE_ID}" \
  -H "Authorization: Bearer ${AGENT_API_TOKEN}")
if ! printf '%s' "$FETCHED_JSON" | grep -q "$DRILL_TITLE"; then
  echo "FAIL: restored recipe mismatch: ${FETCHED_JSON}" >&2
  exit 1
fi

echo "==> PASS: Production checks and Litestream restore drill succeeded!"
