#!/usr/bin/env bash
# One command for every QA gate. Exit code is non-zero if ANY suite fails.
#   qa/run-all.sh                 full: stack + e2e + security + perf + db checks (+ lighthouse if chrome available)
#   qa/run-all.sh e2e security    run only the named suites (e2e security perf db lighthouse static)
# Env: QA_NO_STACK=1 (stack already running), QA_PERF_PROFILE=smoke|full (default full), SKIP_LIGHTHOUSE=1
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"; cd "$HERE"
mkdir -p reports
export PATH="$HERE/.tools/bin:$PATH"
export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-/opt/pw-browsers}"
[ -d node_modules ] || npm ci
SUITES=("$@"); [ ${#SUITES[@]} -eq 0 ] && SUITES=(e2e security perf db lighthouse)
declare -A RESULT
STACK_PID=""
cleanup() { [ -n "$STACK_PID" ] && kill "$STACK_PID" 2>/dev/null; pkill -P $$ 2>/dev/null; true; }
trap cleanup EXIT

if [ "${QA_NO_STACK:-0}" != 1 ]; then
  echo "== booting stack"; bash ./run-stack.sh all > reports/stack.log 2>&1 &
  STACK_PID=$!
  API="${API_ORIGIN:-http://localhost:3000}"; WEB="${WEB_URL:-http://localhost:3001}"
  for i in $(seq 1 240); do
    curl -fs "$API/readyz" >/dev/null 2>&1 && curl -fs "$WEB" >/dev/null 2>&1 && break
    kill -0 "$STACK_PID" 2>/dev/null || { echo "stack exited early, see qa/reports/stack.log"; tail -20 reports/stack.log; exit 3; }
    sleep 1
  done
fi
export QA_NO_STACK=1 QA_STACK_DEFAULTS=1

run() { local name="$1"; shift; echo "== $name"; "$@"; RESULT[$name]=$?; }
for s in "${SUITES[@]}"; do
  case "$s" in
    e2e)        run e2e npx playwright test -c e2e/playwright.config.ts ;;
    security)   run security npx playwright test -c security/playwright.config.ts ;;
    perf)       run perf bash perf/run-perf.sh ;;
    db)         run db bash perf/db/run-db-checks.sh ;;
    lighthouse) if [ "${SKIP_LIGHTHOUSE:-0}" = 1 ]; then RESULT[lighthouse]=0; else run lighthouse npm run -s lighthouse; fi ;;
    static)     run static bash security/static.sh ;;
    *) echo "unknown suite $s"; RESULT[$s]=2 ;;
  esac
done

FAIL=0
{ echo "# QA run $(date -u +%FT%TZ)"; echo; echo "| suite | result |"; echo "|---|---|"; } > reports/run-all-summary.md
for s in "${SUITES[@]}"; do
  r=${RESULT[$s]:-1}; [ "$r" -ne 0 ] && FAIL=1
  echo "| $s | $([ "$r" -eq 0 ] && echo PASS || echo "FAIL ($r)") |" >> reports/run-all-summary.md
done
cat reports/run-all-summary.md
exit $FAIL
