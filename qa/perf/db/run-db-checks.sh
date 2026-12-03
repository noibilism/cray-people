#!/usr/bin/env bash
# EXPLAIN review + N+1 query counts. Exit non-zero if either fails. Both SKIP (exit 0) when no DB/counter is reachable,
# unless QA_DB_REQUIRED=1 (what run-all/CI should set for the real gate).
cd "$(dirname "$0")/../.." || exit 1
rc=0
node perf/db/explain-lists.js || rc=1
node perf/db/count-queries.js || rc=1
exit $rc
