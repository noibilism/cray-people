#!/usr/bin/env bash
# Static security tooling. Writes raw outputs to qa/reports/static/ and a summary to qa/reports/security-static.md.
# Exit non-zero if gosec reports HIGH, govulncheck finds reachable vulns, npm audit has high/critical, or gitleaks finds secrets.
# The OWASP security-audit skill pass is manual (see qa/security/README.md) and recorded by the lead.
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"; QA="$(dirname "$HERE")"; ROOT="$(dirname "$QA")"
export PATH="$QA/.tools/bin:$HOME/go/bin:$PATH"
OUT="$QA/reports/static"; mkdir -p "$OUT"
SUM="$QA/reports/security-static.md"
rc=0
row() { echo "| $1 | $2 | $3 |" >> "$SUM"; }
{ echo "# Static security scan"; echo; echo "Generated $(date -u +%FT%TZ)"; echo; echo "| Tool | Result | Detail |"; echo "|---|---|---|"; } > "$SUM"

have() { command -v "$1" >/dev/null 2>&1; }

# gosec (Go SAST). Fail on HIGH severity.
if have gosec && [ -d "$ROOT/backend" ]; then
  (cd "$ROOT/backend" && gosec -quiet -fmt=json -out="$OUT/gosec.json" -severity=low -exclude-dir=vendor -exclude-dir=third_party ./... >/dev/null 2>"$OUT/gosec.err"); 
  if [ -s "$OUT/gosec.json" ]; then
    H=$(node -e "const j=require('$OUT/gosec.json');const c=s=>(j.Issues||[]).filter(i=>i.severity===s).length;console.log(c('HIGH')+' '+c('MEDIUM')+' '+c('LOW'))")
    set -- $H; row gosec "$([ "$1" -eq 0 ] && echo PASS || { echo FAIL; rc=1; })" "high=$1 medium=$2 low=$3 (see static/gosec.json)"
  else row gosec "ERROR" "no output, see static/gosec.err"; rc=1; fi
else row gosec SKIP "gosec or backend/ missing"; fi

# govulncheck (reachable vulnerable dependencies)
if have govulncheck && [ -d "$ROOT/backend" ]; then
  (cd "$ROOT/backend" && govulncheck ./... > "$OUT/govulncheck.txt" 2>&1); r=$?
  row govulncheck "$([ $r -eq 0 ] && echo PASS || { echo FAIL; rc=1; })" "exit $r (see static/govulncheck.txt)"
else row govulncheck SKIP "not installed or backend/ missing"; fi

# go mod verify (supply chain)
if [ -d "$ROOT/backend" ]; then
  (cd "$ROOT/backend" && go mod verify > "$OUT/gomodverify.txt" 2>&1); r=$?
  row "go mod verify" "$([ $r -eq 0 ] && echo PASS || { echo FAIL; rc=1; })" "$(tail -1 "$OUT/gomodverify.txt")"
fi

# npm audit for frontend (and qa harness itself). Gate: no high/critical.
for d in frontend qa; do
  dir="$ROOT/$d"; [ -f "$dir/package-lock.json" ] || { row "npm audit ($d)" SKIP "no lockfile"; continue; }
  (cd "$dir" && npm audit --audit-level=high --json > "$OUT/npm-audit-$d.json" 2>/dev/null); r=$?
  H=$(node -e "try{const m=require('$OUT/npm-audit-$d.json').metadata.vulnerabilities;console.log((m.high||0)+' '+(m.critical||0)+' '+(m.moderate||0))}catch(e){console.log('? ? ?')}")
  set -- $H
  if [ "$d" = qa ]; then row "npm audit (qa harness, dev tooling, informational)" "$([ $r -eq 0 ] && echo PASS || echo WARN)" "high=$1 critical=$2 moderate=$3 (lhci transitive deps; not shipped)"
  else row "npm audit ($d)" "$([ $r -eq 0 ] && echo PASS || { echo FAIL; rc=1; })" "high=$1 critical=$2 moderate=$3"; fi
done

# Secrets: gitleaks on the working tree, plus trufflehog filesystem if available. .env must be git-ignored.
if have gitleaks; then
  gitleaks detect --no-git --source "$ROOT" --config "$ROOT/.gitleaks.toml" --redact -r "$OUT/gitleaks.json" -f json --exit-code 7 >/dev/null 2>&1; r=$?
  row gitleaks "$([ $r -eq 0 ] && echo PASS || { echo FAIL; rc=1; })" "exit $r (see static/gitleaks.json; allowlist the documented dev TOTP secret and demo password in .gitleaks.toml)"
else row gitleaks SKIP "not installed"; fi
if have trufflehog; then
  trufflehog filesystem "$ROOT" --only-verified --json > "$OUT/trufflehog.json" 2>/dev/null; r=$?
  row trufflehog "$([ -s "$OUT/trufflehog.json" ] && { echo FAIL; rc=1; } || echo PASS)" "verified secrets: $(wc -l < "$OUT/trufflehog.json")"
else row trufflehog SKIP "not installed (optional; gitleaks covers the gate)"; fi
if [ -f "$ROOT/.gitignore" ] && grep -qE '^\.env(\*|$)|^\*\*/\.env' "$ROOT/.gitignore" 2>/dev/null || grep -qE '^\.env' "$ROOT/backend/.gitignore" 2>/dev/null; then row ".env ignored" PASS "gitignore covers .env"; else row ".env ignored" FAIL ".env not git-ignored"; rc=1; fi

# Lockfiles committed and dependencies pinned (no ^ ~ in frontend package.json runtime deps)
if [ -f "$ROOT/frontend/package.json" ]; then
  U=$(node -e "const p=require('$ROOT/frontend/package.json');const d={...p.dependencies,...p.devDependencies};console.log(Object.entries(d).filter(([,v])=>/^[\^~*]|latest/.test(v)).map(([k])=>k).join(','))")
  row "frontend deps pinned" "$([ -z "$U" ] && echo PASS || { echo FAIL; rc=1; })" "${U:-all exact versions}"
fi
cat "$SUM"; exit $rc
