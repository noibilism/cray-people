#!/usr/bin/env bash
# Load test: logs in personas (with TOTP), runs k6, writes qa/reports/perf.md + perf.json. Non-zero exit if a threshold fails.
#   PROFILE=full (200 VUs, ~4.5 min, default) | PROFILE=smoke (3 VUs, 10 s)
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"; QA="$(dirname "$HERE")"
export PATH="$QA/.tools/bin:$PATH"
command -v k6 >/dev/null || { echo "k6 not found. It is vendored by: curl -L https://github.com/grafana/k6/releases/download/v0.55.0/k6-v0.55.0-linux-amd64.tar.gz | tar xz --strip-components=1 -C $QA/.tools/bin k6-v0.55.0-linux-amd64/k6" >&2; exit 4; }
cd "$QA"
node perf/prepare-tokens.js
export QA_PASSWORD="${QA_PASSWORD:-$(node -e "console.log(require('./lib/devenv.js').password())")}"
set +e
k6 run -e PROFILE="${PROFILE:-full}" -e QA_PASSWORD="$QA_PASSWORD" -e TOKENS_FILE="$QA/reports/perf-tokens.json" \
  -e OUT_MD="$QA/reports/perf.md" -e OUT_JSON="$QA/reports/perf.json" "$HERE/k6/load.js"
RC=$?
rm -f "$QA/reports/perf-tokens.json"   # never leave tokens on disk
cat "$QA/reports/perf.md" 2>/dev/null | tail -20
exit $RC
