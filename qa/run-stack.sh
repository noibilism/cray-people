#!/usr/bin/env bash
# Boots the real stack for QA.
#   qa/run-stack.sh all    migrate + seed, then Goravel :3000 and Next :3001 in the foreground (Ctrl-C stops both)
#   qa/run-stack.sh api    migrate + seed + Goravel only (used by Playwright webServer)
#   qa/run-stack.sh web    Next only (production build, `next start`)
#   qa/run-stack.sh seed   migrate + seed only
#   qa/run-stack.sh db     check Postgres is reachable (starts a postgres:16 docker container if QA_DOCKER_DB=1 and docker works)
# Database: whatever backend/.env (DATABASE_URL or DB_*) says. Override with DATABASE_URL / DB_* in the environment.
# The app role must not be superuser/BYPASSRLS (the backend refuses otherwise unless ALLOW_UNSAFE_DB_ROLE=true).
# Overrides: API_PORT(3000) WEB_PORT(3001) QA_API_CMD QA_WEB_CMD QA_SKIP_SEED=1 RATE_LIMIT_IP_PER_MIN (default 100000 so the load test and the authz matrix are not throttled).
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"; ROOT="$(dirname "$HERE")"
API_PORT="${API_PORT:-3000}"; WEB_PORT="${WEB_PORT:-3001}"
export QA_STACK_DEFAULTS=1
# Documented dev credentials (ARCHITECTURE section 10, backend/.env.example). Explicit env values win.
DEV_PW="$(node -e "console.log(require('$HERE/lib/devenv.js').password())")"
DEV_TOTP="$(node -e "console.log(require('$HERE/lib/devenv.js').totpSecret())")"
export APP_ENV="${APP_ENV:-local}" APP_PORT="$API_PORT" APP_HOST="${APP_HOST:-127.0.0.1}" WEB_URL="${WEB_URL:-http://localhost:$WEB_PORT}" \
       CORS_ALLOWED_ORIGINS="${CORS_ALLOWED_ORIGINS:-http://localhost:$WEB_PORT}" COOKIE_SECURE="${COOKIE_SECURE:-false}" \
       RATE_LIMIT_IP_PER_MIN="${RATE_LIMIT_IP_PER_MIN:-100000}" AUTO_MIGRATE=true \
       SEED_DEMO_PASSWORD="${SEED_DEMO_PASSWORD:-$DEV_PW}" SEED_TOTP_SECRET="${SEED_TOTP_SECRET:-$DEV_TOTP}"

ensure_db() {
  local host="${DB_HOST:-127.0.0.1}" port="${DB_PORT:-5432}"
  if [ -n "${DATABASE_URL:-}" ]; then return 0; fi
  if (echo > "/dev/tcp/$host/$port") 2>/dev/null; then return 0; fi
  if [ "${QA_DOCKER_DB:-0}" = 1 ] && command -v docker >/dev/null && docker info >/dev/null 2>&1; then
    docker rm -f crayhr-qa-pg >/dev/null 2>&1 || true
    docker run -d --name crayhr-qa-pg -p "$port:5432" -e POSTGRES_USER="${DB_USERNAME:-cray}" -e POSTGRES_PASSWORD="${DB_PASSWORD:-cray}" -e POSTGRES_DB="${DB_DATABASE:-cray_people}" postgres:16 >/dev/null
    for _ in $(seq 1 60); do (echo > "/dev/tcp/$host/$port") 2>/dev/null && return 0; sleep 1; done
  fi
  echo "QA: Postgres not reachable at $host:$port. Start Postgres 16 (or QA_DOCKER_DB=1 with a working docker) and check backend/.env." >&2
  exit 3
}

seed() {
  [ "${QA_SKIP_SEED:-0}" = 1 ] && return 0
  # `crayhr seed` = migrate + deterministic demo data (idempotent upserts); refuses APP_ENV=production without SEED_PROD=true.
  (cd "$ROOT/backend" && go run . seed)
}
start_api() {
  ensure_db; seed
  cd "$ROOT/backend"
  exec bash -c "${QA_API_CMD:-go run . serve}"
}
start_web() {
  cd "$ROOT/frontend"
  # Real mode: the browser calls same-origin /api/v1 and Next proxies it to API_INTERNAL_URL. Both the rewrite and
  # NEXT_PUBLIC_* are baked at build time, so rebuild when the target changed since the last build.
  export API_INTERNAL_URL="${API_INTERNAL_URL:-http://localhost:$API_PORT}" NEXT_PUBLIC_API_MODE=real CSP_UPGRADE_INSECURE=0 NEXT_PUBLIC_DEV_TENANT="${NEXT_PUBLIC_DEV_TENANT:-cray}" PORT="$WEB_PORT"
  unset NEXT_PUBLIC_API_URL
  if [ -n "${QA_WEB_CMD:-}" ]; then exec bash -c "$QA_WEB_CMD"; fi
  [ -d node_modules ] || npm ci
  if [ ! -d .next ] || [ "$(cat .next/.api-internal 2>/dev/null)" != "$API_INTERNAL_URL" ]; then
    npm run build && echo "$API_INTERNAL_URL" > .next/.api-internal
  fi
  exec npx next start -p "$WEB_PORT"
}

case "${1:-all}" in
  db) ensure_db ;;
  seed) ensure_db; seed ;;
  api) start_api ;;
  web) start_web ;;
  all)
    trap 'kill 0' EXIT INT TERM
    (start_api) & (start_web) & wait ;;
  *) echo "usage: $0 all|api|web|seed|db" >&2; exit 2 ;;
esac
