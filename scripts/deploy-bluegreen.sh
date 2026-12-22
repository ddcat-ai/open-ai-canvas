#!/usr/bin/env bash
set -euo pipefail

# =============================================================================
# Zero-Downtime Blue-Green Deployment for Yingpix (open-ai-canvas)
# Mirrors Zeno's Caddy atomic upstream switch + strict in-flight & worker drain.
#
# Usage:
#   ./scripts/deploy-bluegreen.sh                  # full pull + backup + build + blue/green cutover
#   ./scripts/deploy-bluegreen.sh --backend-only   # rebuild backend only (reuses current web image)
#   ./scripts/deploy-bluegreen.sh --skip-pull      # build from current working tree
#   ./scripts/deploy-bluegreen.sh --skip-backup    # skip pre-deploy pg_dump backup
#   ./scripts/deploy-bluegreen.sh --no-wait-drain  # return immediately after cutover (drain old slot in bg)
# =============================================================================

DEPLOY_DIR="${DEPLOY_DIR:-/opt/open-ai-canvas}"
UPSTREAM_FILE="${UPSTREAM_FILE:-/etc/caddy/yingpix-upstream.caddy}"
CADDYFILE="${CADDYFILE:-/etc/caddy/Caddyfile}"
PUBLIC_HEALTH_URL="${PUBLIC_HEALTH_URL:-https://canvas.yingpix.com/api/health/ready}"
HTTP_DRAIN_TIMEOUT="${HTTP_DRAIN_TIMEOUT:-120}"
WORKER_DRAIN_TIMEOUT="${WORKER_DRAIN_TIMEOUT:-600}"
READY_TIMEOUT="${READY_TIMEOUT:-90}"
KEEP_RELEASES="${KEEP_RELEASES:-3}"

BACKEND_ONLY=false
SKIP_PULL=false
SKIP_BACKUP=false
NO_WAIT_DRAIN=false

for arg in "$@"; do
  case "$arg" in
    --backend-only)  BACKEND_ONLY=true ;;
    --skip-pull)     SKIP_PULL=true ;;
    --skip-backup)   SKIP_BACKUP=true ;;
    --no-wait-drain) NO_WAIT_DRAIN=true ;;
    -h|--help)
      sed -n '4,14p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown option: $arg" >&2
      exit 1
      ;;
  esac
done

cd "$DEPLOY_DIR"

COMPOSE=(docker compose -f docker-compose.deploy.yml -f docker-compose.build.yml -f docker-compose.bluegreen.yml)

# 1. Pull latest code (optional)
if [ "$SKIP_PULL" != "true" ]; then
  BRANCH=$(git rev-parse --abbrev-ref HEAD)
  echo "→ Fetching latest origin/${BRANCH}..."
  git fetch origin "$BRANCH"
  git reset --hard "origin/${BRANCH}"
fi

SHORT_SHA=$(git rev-parse --short HEAD 2>/dev/null || date +%H%M%S)
REL_TAG="rel-$(date +%Y%m%d-%H%M%S)-${SHORT_SHA}"

# 2. Pre-deploy PostgreSQL backup (optional)
if [ "$SKIP_BACKUP" != "true" ] && [ -x "${DEPLOY_DIR}/scripts/backup-postgres.sh" ]; then
  echo "→ Running pre-deploy PostgreSQL backup..."
  "${DEPLOY_DIR}/scripts/backup-postgres.sh"
fi

# 3. Determine active vs standby slot from Caddy upstream file
ACTIVE_PORT="3000"
if [ -f "$UPSTREAM_FILE" ]; then
  if grep -q "127.0.0.1:3001" "$UPSTREAM_FILE"; then
    ACTIVE_PORT="3001"
  elif grep -q "127.0.0.1:3002" "$UPSTREAM_FILE"; then
    ACTIVE_PORT="3002"
  fi
fi

if [ "$ACTIVE_PORT" = "3001" ]; then
  OLD_SLOT="blue"
  OLD_BACKEND_SVC="backend-blue"
  OLD_WEB_SVC="web-blue"
  TARGET_SLOT="green"
  TARGET_BACKEND_SVC="backend-green"
  TARGET_WEB_SVC="web-green"
  TARGET_PORT="3002"
elif [ "$ACTIVE_PORT" = "3002" ]; then
  OLD_SLOT="green"
  OLD_BACKEND_SVC="backend-green"
  OLD_WEB_SVC="web-green"
  TARGET_SLOT="blue"
  TARGET_BACKEND_SVC="backend-blue"
  TARGET_WEB_SVC="web-blue"
  TARGET_PORT="3001"
else
  OLD_SLOT="legacy"
  OLD_BACKEND_SVC="backend"
  OLD_WEB_SVC="web"
  TARGET_SLOT="blue"
  TARGET_BACKEND_SVC="backend-blue"
  TARGET_WEB_SVC="web-blue"
  TARGET_PORT="3001"
fi

echo "→ Live slot: ${OLD_SLOT} (:${ACTIVE_PORT}) | Standby target: ${TARGET_SLOT} (:${TARGET_PORT}) | Release: ${REL_TAG}"

# 4. Build new images while live slot serves traffic undisturbed
if [ "$BACKEND_ONLY" = "true" ]; then
  echo "→ Building backend/migrate images (--backend-only)..."
  "${COMPOSE[@]}" build migrate backend
else
  echo "→ Building migrate, backend, and web images..."
  "${COMPOSE[@]}" build migrate backend web
fi

NEW_BACKEND_IMAGE="open-ai-canvas-backend:${REL_TAG}"
NEW_WEB_IMAGE="open-ai-canvas-web:${REL_TAG}"
docker tag open-ai-canvas-backend:server "$NEW_BACKEND_IMAGE"
docker tag open-ai-canvas-web:server "$NEW_WEB_IMAGE"

# 5. Run idempotent database schema migrations before booting new slot
echo "→ Running schema migration..."
"${COMPOSE[@]}" run --rm migrate

# 6. Start standby slot WITHOUT touching postgres/redis/yingce-agent or live slot
echo "→ Starting standby slot: ${TARGET_BACKEND_SVC} + ${TARGET_WEB_SVC} (:${TARGET_PORT})..."
if [ "$TARGET_SLOT" = "blue" ]; then
  CANVAS_BACKEND_BLUE_IMAGE="$NEW_BACKEND_IMAGE" \
  CANVAS_WEB_BLUE_IMAGE="$NEW_WEB_IMAGE" \
    "${COMPOSE[@]}" up -d --no-deps --force-recreate "$TARGET_BACKEND_SVC" "$TARGET_WEB_SVC"
else
  CANVAS_BACKEND_GREEN_IMAGE="$NEW_BACKEND_IMAGE" \
  CANVAS_WEB_GREEN_IMAGE="$NEW_WEB_IMAGE" \
    "${COMPOSE[@]}" up -d --no-deps --force-recreate "$TARGET_BACKEND_SVC" "$TARGET_WEB_SVC"
fi

# 7. Wait for standby end-to-end readiness (web nginx -> backend /api/health/ready)
READY=false
for i in $(seq 1 "$READY_TIMEOUT"); do
  RESP=$(curl -sf --max-time 3 "http://127.0.0.1:${TARGET_PORT}/api/health/ready" 2>/dev/null || true)
  if echo "$RESP" | grep -q '"ready":true'; then
    echo "→ Standby ${TARGET_SLOT} (:${TARGET_PORT}) ready at ${i}s!"
    READY=true
    break
  fi
  sleep 1
done

if [ "$READY" != "true" ]; then
  echo "ERROR: Standby ${TARGET_SLOT} failed readiness check after ${READY_TIMEOUT}s! Live slot ${OLD_SLOT} (:${ACTIVE_PORT}) untouched." >&2
  "${COMPOSE[@]}" logs --tail 60 "$TARGET_BACKEND_SVC" "$TARGET_WEB_SVC" >&2 || true
  "${COMPOSE[@]}" rm -sf "$TARGET_WEB_SVC" "$TARGET_BACKEND_SVC" >/dev/null 2>&1 || true
  exit 1
fi

# 8. Atomically switch Caddy upstream to standby slot (0ms cutover)
echo "→ Switching Caddy upstream: 127.0.0.1:${ACTIVE_PORT} -> 127.0.0.1:${TARGET_PORT}"
cat > "${UPSTREAM_FILE}.tmp" <<EOF
(yingpix_proxy) {
	reverse_proxy 127.0.0.1:${TARGET_PORT} {
		flush_interval -1
	}
}
EOF
mv "${UPSTREAM_FILE}.tmp" "${UPSTREAM_FILE}"
caddy validate --config "${CADDYFILE}" >/dev/null
systemctl reload caddy
echo "→ Caddy reloaded! 100% of new traffic now served by ${TARGET_SLOT} (:${TARGET_PORT})."

# Quick public smoke check
if curl -sf --max-time 5 "$PUBLIC_HEALTH_URL" | grep -q '"ready":true'; then
  echo "→ Public health verified OK (${PUBLIC_HEALTH_URL})."
else
  echo "WARNING: Public health check did not immediately return ready=true; check Caddy/backend logs." >&2
fi

# 9. Gracefully drain old slot (HTTP/SSE first, then SIGTERM backend worker drain)
drain_old_slot() {
  sleep 2
  OLD_WEB_CID=$("${COMPOSE[@]}" ps -q "$OLD_WEB_SVC" 2>/dev/null || true)
  OLD_BACKEND_CID=$("${COMPOSE[@]}" ps -q "$OLD_BACKEND_SVC" 2>/dev/null || true)

  if [ -n "$OLD_WEB_CID" ]; then
    echo "→ Draining HTTP/SSE connections on old ${OLD_SLOT} (:${ACTIVE_PORT}, max ${HTTP_DRAIN_TIMEOUT}s)..."
    ZERO_STREAK=0
    ELAPSED=0
    while [ "$ELAPSED" -lt "$HTTP_DRAIN_TIMEOUT" ]; do
      ACTIVE=$(ss -Htn state established "( sport = :${ACTIVE_PORT} )" 2>/dev/null | wc -l | tr -d ' ')
      ACTIVE="${ACTIVE:-0}"
      if [ "$ACTIVE" -eq 0 ]; then
        ZERO_STREAK=$((ZERO_STREAK + 1))
        if [ "$ZERO_STREAK" -ge 3 ]; then
          echo "→ Old web :${ACTIVE_PORT} drained (0 established connections for 3s)."
          break
        fi
      else
        ZERO_STREAK=0
        if [ $((ELAPSED % 5)) -eq 0 ]; then
          echo "  [drain web :${ACTIVE_PORT}] active TCP=${ACTIVE} (${ELAPSED}s/${HTTP_DRAIN_TIMEOUT}s)"
        fi
      fi
      sleep 1
      ELAPSED=$((ELAPSED + 1))
    done
    docker stop -t 15 "$OLD_WEB_CID" >/dev/null 2>&1 || true
    docker rm -f "$OLD_WEB_CID" >/dev/null 2>&1 || true
    echo "→ Removed old ${OLD_WEB_SVC}."
  fi

  if [ -n "$OLD_BACKEND_CID" ]; then
    echo "→ Sending SIGTERM to old ${OLD_BACKEND_SVC} to finish active background tasks (max ${WORKER_DRAIN_TIMEOUT}s)..."
    docker stop -t "$WORKER_DRAIN_TIMEOUT" "$OLD_BACKEND_CID" >/dev/null 2>&1 || true
    docker rm -f "$OLD_BACKEND_CID" >/dev/null 2>&1 || true
    echo "→ Old ${OLD_BACKEND_SVC} drained and removed cleanly."
  fi

  # Prune old release image tags beyond KEEP_RELEASES
  for repo in open-ai-canvas-backend open-ai-canvas-web; do
    docker images --format '{{.Repository}}:{{.Tag}}' "$repo" \
      | grep ':rel-' \
      | sort -r \
      | tail -n +$((KEEP_RELEASES + 1)) \
      | xargs -r docker rmi >/dev/null 2>&1 || true
  done
}

if [ "$NO_WAIT_DRAIN" = "true" ]; then
  echo "→ Draining old slot ${OLD_SLOT} in background (log: /tmp/yingpix-drain-${OLD_SLOT}.log)..."
  ( drain_old_slot ) >"/tmp/yingpix-drain-${OLD_SLOT}.log" 2>&1 &
  disown
else
  drain_old_slot
fi

echo "→ Rollout complete! Active slot: ${TARGET_SLOT} (:${TARGET_PORT}) | Release: ${REL_TAG}"
