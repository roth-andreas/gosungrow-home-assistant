#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
fixture=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/gosungrow-dashboard.XXXXXX")
core_image=${HA_CORE_IMAGE:-ghcr.io/home-assistant/home-assistant:2026.9.3}
container="gosungrow-dashboard-$RANDOM-$RANDOM"
cleanup() {
  local status=$?
  if (( status )); then docker logs "$container" || true; fi
  docker rm -fv "$container" >/dev/null 2>&1 || true
  rm -rf "$fixture" 2>/dev/null || sudo rm -rf "$fixture"
  return "$status"
}
trap cleanup EXIT

mkdir -p "$fixture/www/gosungrow"
cp tools/ha-e2e/configuration.yaml "$fixture/configuration.yaml"
asset=addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js
hash=$(sha256sum "$asset" | awk '{print $1}')
docker run -d --name "$container" -p 127.0.0.1::8123 \
  -v "$fixture:/config" "$core_image" >/dev/null
HA_E2E_URL="http://$(docker port "$container" 8123/tcp)" \
HA_E2E_CONFIG_DIR="$fixture" \
HA_E2E_RESOURCE_URL="/local/gosungrow/gosungrow-dashboard-cards.${hash:0:12}.js" \
HA_E2E_RESOURCE_HASH="$hash" \
  node tools/ha-e2e/dashboard_resource_smoke.mjs
