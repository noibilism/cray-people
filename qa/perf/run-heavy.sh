#!/usr/bin/env bash
# Heavy-path k6 run (see k6/heavy.js). Env: PROFILE=full|smoke, THINK=1 (seconds), VUS=200, OUT_MD, OUT_JSON, API_ORIGIN, QA_TENANT.
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"; QA="$(dirname "$HERE")"
export PATH="$QA/.tools/bin:$PATH"; export QA_STACK_DEFAULTS=1
cd "$QA"
node perf/prepare-tokens.js
export QA_PASSWORD="${QA_PASSWORD:-$(node -e "console.log(require('./lib/devenv.js').password())")}"
set +e
k6 run -e PROFILE="${PROFILE:-full}" -e THINK="${THINK:-1}" -e VUS="${VUS:-200}" -e QA_PASSWORD="$QA_PASSWORD" -e TOKENS_FILE="$QA/reports/perf-tokens.json" \
  -e OUT_MD="${OUT_MD:-$QA/reports/perf-heavy.md}" -e OUT_JSON="${OUT_JSON:-$QA/reports/perf-heavy.json}" "$HERE/k6/heavy.js"
RC=$?
rm -f "$QA/reports/perf-tokens.json"
exit $RC
