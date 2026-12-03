#!/usr/bin/env bash
# Runs every backend package against its own freshly created, freshly seeded database, so
# one package's test data can never change another's counts. Usage: qa/backend-tests.sh [pkg...] [-- go test flags]; QA_TEST_DB_PREFIX isolates concurrent runs
set -u
cd "$(dirname "$0")/../backend"
PGU=${PGU:-postgres}
pkgs=(); flags=()
while [ $# -gt 0 ]; do if [ "$1" = "--" ]; then shift; flags=("$@"); break; fi; pkgs+=("$1"); shift; done
[ ${#pkgs[@]} -eq 0 ] && mapfile -t pkgs < <(go list ./... | grep -E "/app/(core|lib|modules)" )
fail=0
for p in "${pkgs[@]}"; do
  db="${QA_TEST_DB_PREFIX:-cray_t_}$(echo "$p" | sed 's#.*/##; s#[^a-z0-9]#_#g')"
  su "$PGU" -c "psql -qc 'drop database if exists $db' -c 'create database $db owner cray'" >/dev/null 2>&1
  out=$(TEST_DB_DATABASE=$db go test -count=1 -p 1 "${flags[@]}" "$p" 2>&1)
  rc=$?
  echo "$out" | grep -aE "^(ok |FAIL|--- FAIL|panic|\?)" 
  [ $rc -ne 0 ] && { fail=1; echo "$out" | grep -av "^\[HTTP\]" | grep -aE "Error Trace|Error:|expected|actual|Messages" | cut -c1-240 | head -12; }
  su "$PGU" -c "psql -qc 'drop database if exists $db'" >/dev/null 2>&1
done
exit $fail
