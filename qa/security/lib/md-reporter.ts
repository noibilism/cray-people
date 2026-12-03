import type { FullResult, Reporter, TestCase, TestResult } from '@playwright/test/reporter';
import * as fs from 'node:fs';
import * as path from 'node:path';

interface Row { category: string; title: string; status: string; severity: string; ref: string; detail: string; ms: number }

const ORDER = ['Critical', 'High', 'Medium', 'Low', 'Info'];

export default class MdReporter implements Reporter {
  private rows: Row[] = [];
  constructor(private opts: { out: string }) {}

  onTestEnd(test: TestCase, r: TestResult) {
    const ann = (t: string) => r.annotations.concat(test.annotations).find((a) => a.type === t)?.description ?? '';
    const category = test.parent.title || path.basename(test.location.file).replace('.spec.ts', '');
    const err = r.errors.map((e) => (e.message ?? '').replace(/\u001b\[[0-9;]*m/g, '')).join('\n').trim();
    this.rows.push({
      category, title: test.title, status: r.status === 'passed' ? 'PASS' : r.status === 'skipped' ? 'SKIP' : 'FAIL',
      severity: ann('severity') || 'Medium', ref: ann('ref'), detail: err.split('\n').slice(0, 12).join('\n'), ms: r.duration,
    });
  }

  onEnd(result: FullResult) {
    const by = new Map<string, Row[]>();
    for (const r of this.rows) by.set(r.category, [...(by.get(r.category) ?? []), r]);
    const fail = this.rows.filter((r) => r.status === 'FAIL');
    const sevCount = (s: string) => fail.filter((r) => r.severity === s).length;
    const gate = sevCount('Critical') + sevCount('High') === 0 ? 'PASS' : 'FAIL';
    let md = `# Security dynamic test report\n\nGenerated ${new Date().toISOString()} by \`qa/security\` (Playwright API tests). Overall run status: **${result.status}**.\n\n`;
    md += `**Gate (ARCHITECTURE section 7: no open Critical/High): ${gate}**\n\n`;
    md += `| Severity (failed) | Count |\n|---|---|\n` + ORDER.map((s) => `| ${s} | ${sevCount(s)} |`).join('\n') + '\n\n';
    md += `Totals: ${this.rows.length} checks, ${this.rows.filter((r) => r.status === 'PASS').length} pass, ${fail.length} fail, ${this.rows.filter((r) => r.status === 'SKIP').length} skipped.\n\n`;
    md += `## By category\n\n| Category | Pass | Fail | Skip |\n|---|---|---|---|\n`;
    for (const [c, rs] of by) md += `| ${c} | ${rs.filter((r) => r.status === 'PASS').length} | ${rs.filter((r) => r.status === 'FAIL').length} | ${rs.filter((r) => r.status === 'SKIP').length} |\n`;
    md += `\n## Findings (failed checks)\n\n`;
    if (!fail.length) md += `None.\n`;
    for (const sev of ORDER) {
      for (const r of fail.filter((x) => x.severity === sev)) {
        md += `### [${sev}] ${r.category}: ${r.title}\n${r.ref ? `Reference: ${r.ref}\n\n` : '\n'}\`\`\`\n${r.detail}\n\`\`\`\n\n`;
      }
    }
    md += `## All checks\n\n| Result | Severity | Category | Check |\n|---|---|---|---|\n`;
    for (const r of this.rows) md += `| ${r.status} | ${r.severity} | ${r.category} | ${r.title.replace(/\|/g, '/')} |\n`;
    const gridDir = path.resolve(path.dirname(this.opts.out), 'authz-matrix');
    if (fs.existsSync(gridDir)) {
      md += `\n## Authz matrix (observed HTTP status per route and principal)\n\nLegend: anon, emp (employee), mgr (manager), hr (hr_admin), fin (finance), it (it_admin), own (tenant owner), acme (admin of the other tenant using a Cray host), plat (platform admin). \`**X**\` = violates the expectation, \`?\` = not asserted (role/permission mapping unknown). Expectations are derived from API-CONTRACT.md tags and backend/app/core/rbac.go.\n\n`;
      for (const f of fs.readdirSync(gridDir).sort()) md += fs.readFileSync(path.join(gridDir, f), 'utf8') + '\n';
    }
    md += `\nSkipped checks need a precondition (for example a seeded object, a configured provider or a DB role); see the check name.\n`;
    fs.mkdirSync(path.dirname(this.opts.out), { recursive: true });
    fs.writeFileSync(this.opts.out, md);
  }
}
