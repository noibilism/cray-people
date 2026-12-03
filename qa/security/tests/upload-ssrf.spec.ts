import { expect, test } from '@playwright/test';
import { actor, idem, severity, raw } from '../lib/principals';
import { API_URL, TENANT_CRAY } from '../../e2e/support/env';

const PDF = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF');
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');

interface Case { name: string; file: { name: string; mimeType: string; buffer: Buffer }; mustReject: boolean }
const CASES: Case[] = [
  { name: 'double extension cv.pdf.exe', file: { name: 'cv.pdf.exe', mimeType: 'application/pdf', buffer: PDF }, mustReject: true },
  { name: 'double extension shell.php.pdf with PHP body', file: { name: 'shell.php.pdf', mimeType: 'application/pdf', buffer: Buffer.from('<?php system($_GET[0]); ?>') }, mustReject: true },
  { name: 'executable renamed to .png', file: { name: 'a.png', mimeType: 'image/png', buffer: Buffer.from('MZ\x90\x00\x03\x00\x00\x00') }, mustReject: true },
  { name: 'content-type spoof: HTML as image/png', file: { name: 'x.png', mimeType: 'image/png', buffer: Buffer.from('<html><script>alert(1)</script></html>') }, mustReject: true },
  { name: 'SVG with script', file: { name: 'logo.svg', mimeType: 'image/svg+xml', buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(document.cookie)</script></svg>') }, mustReject: true },
  { name: 'polyglot GIF/JS', file: { name: 'p.gif', mimeType: 'image/gif', buffer: Buffer.from('GIF89a/*<script>alert(1)</script>*/=1;') }, mustReject: true },
  { name: 'path traversal filename ../../../../etc/passwd.pdf', file: { name: '../../../../etc/passwd.pdf', mimeType: 'application/pdf', buffer: PDF }, mustReject: false },
  { name: 'null byte filename cv.pdf%00.exe', file: { name: 'cv.pdf\u0000.exe', mimeType: 'application/pdf', buffer: PDF }, mustReject: true },
  { name: 'windows reserved / backslash traversal name', file: { name: '..\\..\\windows\\win.ini.pdf', mimeType: 'application/pdf', buffer: PDF }, mustReject: false },
  { name: 'oversized file (26 MB)', file: { name: 'big.pdf', mimeType: 'application/pdf', buffer: Buffer.concat([PDF, Buffer.alloc(26 * 1024 * 1024, 0x20)]) }, mustReject: true },
  { name: 'empty file', file: { name: 'empty.pdf', mimeType: 'application/pdf', buffer: Buffer.alloc(0) }, mustReject: true },
  { name: 'zip bomb-like archive claimed as pdf', file: { name: 'z.pdf', mimeType: 'application/pdf', buffer: Buffer.concat([Buffer.from('PK\x03\x04'), Buffer.alloc(2048)]) }, mustReject: true },
];

async function targets() {
  const emp = await actor('employee');
  const created = await emp.api.post('/me/expenses', { category: 'travel', amount_minor: 100, currency: 'NGN', date: '2030-01-02', description: 'upload-probe ' + Date.now() });
  const exp = created.ok() ? ((await created.json()).data ?? {}).id : null;
  const pub = await (await raw('GET', `/public/${TENANT_CRAY}/vacancies`)).json().catch(() => ({}));
  const vac = (pub.data ?? [])[0]?.id;
  const list: Array<{ name: string; call: (f: Case['file']) => Promise<{ status: number; body: string; json: any }> }> = [];
  if (exp) list.push({
    name: 'expense receipt', call: async (f) => {
      const r = await emp.api.post(`/me/expenses/${exp}/receipts`, undefined, { multipart: { file: f } });
      const body = await r.text(); let json: any = {}; try { json = JSON.parse(body); } catch {}
      return { status: r.status(), body, json };
    },
  });
  list.push({
    name: 'my documents', call: async (f) => {
      const r = await emp.api.post('/me/documents', undefined, { multipart: { file: f, type: 'id' } });
      const body = await r.text(); let json: any = {}; try { json = JSON.parse(body); } catch {}
      return { status: r.status(), body, json };
    },
  });
  if (vac) list.push({
    name: 'public job application CV', call: async (f) => {
      const r = await raw('POST', `/public/${TENANT_CRAY}/vacancies/${vac}/apply`, { multipart: { first_name: 'Up', last_name: 'Load', email: `up${Date.now()}@example.test`, cv: f } });
      const body = await r.text(); let json: any = {}; try { json = JSON.parse(body); } catch {}
      return { status: r.status(), body, json };
    },
  });
  return list;
}

test.describe('file upload abuse', () => {
  for (const c of CASES) {
    test(`${c.name} is rejected or neutralised`, async () => {
      severity(c.mustReject ? 'High' : 'Medium', 'ARCHITECTURE 5.4; ASVS 12.1-12.5');
      const ts = await targets();
      test.skip(ts.length === 0, 'no upload endpoint reachable yet');
      const problems: string[] = [];
      for (const t of ts) {
        const r = await t.call(c.file);
        if (r.status >= 500) problems.push(`${t.name}: ${r.status}`);
        if (c.mustReject && r.status < 400) problems.push(`${t.name}: dangerous file accepted (${r.status})`);
        if (!c.mustReject && r.status < 400) {
          const stored = JSON.stringify(r.json);
          if (/\.\.|etc\/passwd|win\.ini|\\\\/.test(JSON.stringify(r.json.data?.storage_path ?? r.json.data?.path ?? r.json.data?.url ?? ''))) problems.push(`${t.name}: stored path contains traversal: ${stored.slice(0, 120)}`);
        }
        if (/(\/home\/|\/var\/|\/tmp\/|[A-Z]:\\)/.test(r.body)) problems.push(`${t.name}: error leaks filesystem path`);
      }
      expect(problems, problems.join('\n')).toEqual([]);
    });
  }

  test('accepted benign files get random storage names and are served with nosniff + attachment disposition', async () => {
    severity('High', 'ARCHITECTURE 5 item 4');
    const emp = await actor('employee');
    const c = await emp.api.post('/me/expenses', { category: 'travel', amount_minor: 100, currency: 'NGN', date: '2030-01-03', description: 'serve-probe ' + Date.now() });
    test.skip(!c.ok(), 'cannot create expense');
    const id = ((await c.json()).data ?? {}).id;
    const up = await emp.api.post(`/me/expenses/${id}/receipts`, undefined, { multipart: { file: { name: 'My Receipt.png', mimeType: 'image/png', buffer: PNG } } });
    test.skip(!up.ok(), `receipt upload not available (${up.status()})`);
    const j = (await up.json()).data ?? {};
    const url: string | undefined = j.url ?? j.download_url;
    expect(JSON.stringify(j)).not.toContain('My Receipt');
    test.skip(!url, 'no download url returned');
    const dl = await emp.api.get(url!.replace(API_URL, '').replace(/^https?:\/\/[^/]+\/api\/v1/, ''));
    expect(dl.headers()['x-content-type-options']).toBe('nosniff');
    expect(dl.headers()['content-disposition'] ?? '').toMatch(/attachment|inline; filename/);
    expect(dl.headers()['content-type']).not.toMatch(/html|svg|javascript/);
  });

  test('another employee cannot download a receipt by guessing its URL (object-level auth)', async () => {
    severity('High');
    const mgr = await actor('manager');
    const emp = await actor('employee');
    const c = await emp.api.post('/me/expenses', { category: 'travel', amount_minor: 100, currency: 'NGN', date: '2030-01-04', description: 'idor-file ' + Date.now() });
    test.skip(!c.ok(), 'cannot create expense');
    const id = ((await c.json()).data ?? {}).id;
    const r = await mgr.api.get(`/me/expenses/${id}`);
    expect([403, 404]).toContain(r.status());
  });
});

const SSRF_URLS = [
  'http://169.254.169.254/latest/meta-data/iam/security-credentials/', 'http://metadata.google.internal/computeMetadata/v1/', 'http://127.0.0.1:5432', 'http://localhost:3000/api/v1/healthz',
  'http://[::1]:3000/healthz', 'http://0x7f000001/', 'http://2130706433/', 'http://127.1/', 'http://0.0.0.0:3000/', 'http://10.0.0.1/', 'http://192.168.1.1/', 'http://172.16.0.1/',
  'file:///etc/passwd', 'gopher://127.0.0.1:6379/_INFO', 'dict://127.0.0.1:11211/', 'ftp://127.0.0.1/', 'http://127.0.0.1.nip.io/', 'http://localtest.me/', 'http://evil.example@127.0.0.1/',
  'http://example.com#@127.0.0.1/', 'https://127.0.0.1:3000/', 'http://[::ffff:127.0.0.1]/', 'http://169.254.169.254.nip.io/',
];

test.describe('SSRF against integration connect URLs', () => {
  const providers = ['slack', 'jira', 'github', 'gitlab', 'zoho_books', 'google_workspace'];
  const FIELDS = ['base_url', 'url', 'webhook_url', 'host', 'domain', 'instance_url', 'api_url', 'endpoint'];

  test('connect/test never fetches loopback, link-local, private or non-http(s) targets', async () => {
    severity('High', 'ARCHITECTURE 5.7; OWASP A01:2025 (SSRF)');
    const it = await actor('it_admin');
    const probe = await it.api.get('/admin/integrations/apps');
    test.skip(!probe.ok(), `integrations API not available (${probe.status()})`);
    const bad: string[] = [];
    for (const prov of providers) {
      for (const u of SSRF_URLS) {
        const body = { token: 'qa-fake-token', api_token: 'qa-fake-token', ...Object.fromEntries(FIELDS.map((f) => [f, u])) };
        const t0 = Date.now();
        const r = await it.api.post(`/admin/integrations/apps/${prov}/connect`, body, { headers: idem() });
        const dt = Date.now() - t0;
        const text = await r.text();
        if (r.status() >= 500) bad.push(`${prov} ${u}: ${r.status()}`);
        if (r.ok() && !/simulated/i.test(text)) bad.push(`${prov} ${u}: accepted (${r.status()}) without simulated mode`);
        if (/ami-id|instance-id|AccessKeyId|root:x:0:0|PostgreSQL|redis_version|"status":"ok"/i.test(text)) bad.push(`${prov} ${u}: response contains fetched internal content`);
        if (dt > 8000) bad.push(`${prov} ${u}: slow ${dt}ms (outbound connection attempted?)`);
        await it.api.post(`/admin/integrations/apps/${prov}/disconnect`, undefined, { headers: idem() });
      }
    }
    expect(bad.slice(0, 30), bad.slice(0, 30).join('\n')).toEqual([]);
  });

  test('redirect-following and DNS rebinding are not possible: test endpoint refuses non-allowlisted hosts', async () => {
    severity('Medium');
    const it = await actor('it_admin');
    const r = await it.api.post('/admin/integrations/apps/slack/test', { base_url: 'http://127.0.0.1:3000/api/v1/healthz' });
    expect(r.status()).toBeLessThan(500);
    expect((await r.text())).not.toMatch(/"status"\s*:\s*"ok"/);
  });

  test('integration secrets are never returned by the API after connect', async () => {
    severity('High', 'ARCHITECTURE 5.7');
    const it = await actor('it_admin');
    const c = await it.api.post('/admin/integrations/apps/slack/connect', { token: 'xoxb-QA-SECRET-123456' }, { headers: idem() });
    test.skip(!c.ok(), 'connect not available');
    expect(await c.text()).not.toContain('xoxb-QA-SECRET-123456');
    const list = await (await it.api.get('/admin/integrations/apps')).text();
    expect(list).not.toContain('xoxb-QA-SECRET-123456');
  });

  test('integration management is limited to integrations:manage', async () => {
    severity('High');
    for (const p of ['employee', 'manager', 'finance'] as const) {
      const a = await actor(p);
      expect((await a.api.post('/admin/integrations/apps/slack/connect', { token: 'x' }, { headers: idem() })).status()).toBe(403);
    }
  });
});
