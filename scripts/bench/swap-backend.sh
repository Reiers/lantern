#!/usr/bin/env bash
# swap-backend.sh — flip the Curio-PDP chain backend between Lantern and Forest
# in the stock skiff docker-compose stack. Waits for /pdp/ping 200 before
# returning. Designed to run on the skiff docker host (e.g. node2 for the
# published M3 run).
#
# Usage:
#   ./swap-backend.sh lantern   # chain = Lantern on docker host (172.17.0.1:1234)
#   ./swap-backend.sh forest    # chain = bundled Forest service (dns4 forest:2345)
#
# Env overrides:
#   SKIFF_DIR         directory containing docker-compose.yaml for the skiff
#                     stack (default: ~/m2/curio/docker/skiff)
#   LANTERN_FULLNODE_API_INFO
#                     JWT:multiaddr to inject when swapping to Lantern. If
#                     unset, the script reads it from the currently-running
#                     skiff container as a one-time capture.
#   PDP_PING_URL      URL to poll until 200 (default: http://127.0.0.1/pdp/ping)
#   PING_TIMEOUT_S    seconds to wait for /pdp/ping (default: 300)

set -euo pipefail

BACKEND="${1:-}"
if [[ "$BACKEND" != "lantern" && "$BACKEND" != "forest" ]]; then
  echo "usage: $0 {lantern|forest}" >&2
  exit 64
fi

SKIFF_DIR="${SKIFF_DIR:-$HOME/m2/curio/docker/skiff}"
PDP_PING_URL="${PDP_PING_URL:-http://127.0.0.1/pdp/ping}"
PING_TIMEOUT_S="${PING_TIMEOUT_S:-300}"

cd "$SKIFF_DIR"

# Capture the Lantern FULLNODE_API_INFO from the running skiff if not supplied.
if [[ -z "${LANTERN_FULLNODE_API_INFO:-}" ]]; then
  if docker ps --format '{{.Names}}' | grep -q '^skiff$'; then
    CAPTURED="$(docker exec skiff printenv FULLNODE_API_INFO 2>/dev/null || true)"
    if [[ -n "$CAPTURED" && "$CAPTURED" == *"172.17.0.1:1234"* ]]; then
      LANTERN_FULLNODE_API_INFO="$CAPTURED"
    fi
  fi
fi

if [[ "$BACKEND" == "lantern" && -z "${LANTERN_FULLNODE_API_INFO:-}" ]]; then
  echo "ERROR: LANTERN_FULLNODE_API_INFO not set and could not capture it from a running skiff container." >&2
  echo "       Export it manually: LANTERN_FULLNODE_API_INFO=<jwt>:/ip4/172.17.0.1/tcp/1234/http" >&2
  exit 65
fi

case "$BACKEND" in
  lantern)
    export FULLNODE_API_INFO="$LANTERN_FULLNODE_API_INFO"
    OVERLAYS=(-f docker-compose.yaml -f docker-compose.calibnet.yaml -f docker-compose.lantern.yaml)
    SERVICES=(yugabyte skiff)
    # stop forest if it's up, to free RAM/IO for the Lantern run
    docker compose -f docker-compose.yaml -f docker-compose.calibnet.yaml stop forest >/dev/null 2>&1 || true
    ;;
  forest)
    # Unset FULLNODE_API_INFO so the skiff entrypoint auto-builds from Forest token.
    unset FULLNODE_API_INFO || true
    OVERLAYS=(-f docker-compose.yaml -f docker-compose.calibnet.yaml)
    SERVICES=(yugabyte forest skiff)
    ;;
esac

echo "=== Swapping Curio-PDP chain backend -> $BACKEND ==="
echo "    SKIFF_DIR=$SKIFF_DIR"
echo "    overlays=${OVERLAYS[*]}"

# Stop skiff before we change its env so we don't half-reconfigure a live container.
docker compose "${OVERLAYS[@]}" stop skiff >/dev/null 2>&1 || true
# For forest: make sure forest is up and waited to RPC-ready; then re-up skiff.
# For lantern: just re-up skiff with the new env.
docker compose "${OVERLAYS[@]}" up -d "${SERVICES[@]}"

echo "=== Waiting for $PDP_PING_URL (up to ${PING_TIMEOUT_S}s) ==="
start_ts=$(date +%s)
while :; do
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 3 "$PDP_PING_URL" || true)
  if [[ "$code" == "200" ]]; then
    echo "    PDP ping OK after $(( $(date +%s) - start_ts ))s"
    break
  fi
  if (( $(date +%s) - start_ts > PING_TIMEOUT_S )); then
    echo "ERROR: /pdp/ping did not return 200 within ${PING_TIMEOUT_S}s (last=$code)" >&2
    docker logs skiff --tail 30 >&2 || true
    exit 66
  fi
  sleep 3
done

echo "=== skiff env after swap ==="
docker exec skiff printenv | grep -E 'FULLNODE_API_INFO|FOREST_HOST' | sed 's/\(FULLNODE_API_INFO=[^:]*\).*/\1:<...>/' || true

echo "=== backend swap -> $BACKEND complete ==="
