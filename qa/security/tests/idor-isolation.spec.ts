import { expect, test } from '@playwright/test';
import { actor, idem, send, severity } from '../lib/principals';
import { parseContract, materialize } from '../lib/routes';

/** Collect ids visible to tenant A through list endpoints, then replay them with tenant B and cross-user tokens. */
const LIST_ENDPOINTS: Array<{ path: string; as: 'hr_admin' | 'finance' | 'it_admin'; detail: (id: string) => string }> = [
  { path: '/admin/people', as: 'hr_admin', detail: (id) => `/admin/people/${id}` },
  { path: '/admin/payroll/runs', as: 'finance', detail: (id) => `/admin/payroll/runs/${id}` },
  { path: '/admin/expenses', as: 'finance', detail: (id) => `/admin/expenses/${id}` },
  { path: '/admin/recruitment/applications', as: 'hr_admin', detail: (id) => `/admin/recruitment/applications/${id}` },
  { path: '/admin/recruitment/vacancies', as: 'hr_admin', detail: (id) => `/admin/recruitment/vacancies/${id}` },
  { path: '/admin/assets', as: 'it_admin', detail: (id) => `/admin/assets/${id}` },
  { path: '/admin/surveys', as: 'hr_admin', detail: (id) => `/admin/surveys/${id}/results` },
  { path: '/admin/learning/courses', as: 'hr_admin', detail: (id) => `/admin/learning/courses/${id}/stats` },
  { path: '/admin/onboarding', as: 'hr_admin', detail: (id) => `/admin/onboarding/${id}` },
  { path: '/admin/users', as: 'hr_admin', detail: (id) => `/admin/users/${id}` },
  { path: '/admin/reports/runs', as: 'hr_admin', detail: (id) => `/admin/reports/runs/${id}/download` },
  { path: '/admin/integrations/activity', as: 'it_admin', detail: (id) => `/admin/integrations/activity/${id}/retry` },
  { path: '/admin/departments', as: 'hr_admin', detail: (id) => `/admin/departments/${id}` },
  { path: '/admin/policies', as: 'hr_admin', detail: (id) => `/admin/policies/${id}/acknowledgements` },
];

test.describe('IDOR and tenant isolation', () => {
  for (const ep of LIST_ENDPOINTS) {
    test(`tenant B admin cannot reach ${ep.path} objects of tenant A by id`, async () => {
      severity('Critical', 'ARCHITECTURE 1b isolation hard gate; OWASP A01:2025');
      const owner = await actor(ep.as);
      const other = await actor('other_tenant_admin');
      // The Acme admin is probed on both the Cray host header and on its own (Acme) host: Cray ids must be invisible either way.
      const res = await owner.api.get(ep.path, { params: { limit: 20 } });
      test.skip(!res.ok(), `list ${ep.path} not available yet (${res.status()})`);
      const ids: string[] = ((await res.json()).data ?? []).map((x: { id: string }) => x.id).filter(Boolean).slice(0, 15);
      test.skip(ids.length === 0, 'no ids to probe');
      const leaks: string[] = [];
      for (const id of ids) {
        for (const [label, who, tenant] of [['acme token on cray host', other.api, 'cray'], ['acme token on acme host', other.api, 'acme']] as const) {
          const prev = who.tenant; who.tenant = tenant;
          for (const method of ['GET', 'POST'] as const) {
            const r = await send(who, method, ep.detail(id), { headers: idem() });
            const body = await r.text();
            if (![401, 403, 404].includes(r.status())) leaks.push(`${label} ${method} ${ep.detail(id)} -> ${r.status()}`);
            if (body.includes(id) && r.status() === 404 && /cray|other tenant|exists/i.test(body)) leaks.push(`${label}: error message reveals existence for ${id}`);
          }
          who.tenant = prev;
        }
      }
      expect(leaks, leaks.join('\n')).toEqual([]);
    });
  }

  test('employee A cannot read employee B own-data resources by id (horizontal IDOR)', async () => {
    severity('High', 'OWASP A01:2025 IDOR; ASVS 4.2.1');
    const emp = await actor('employee');
    const mgr = await actor('manager');
    const mine = await (await emp.api.get('/me/payslips')).json();
    const ids: string[] = (mine.data ?? []).map((x: { id: string }) => x.id).slice(0, 5);
    test.skip(ids.length === 0, 'no payslips');
    for (const id of ids) {
      for (const suffix of ['', '/pdf']) {
        const r = await mgr.api.get(`/me/payslips/${id}${suffix}`);
        expect([403, 404], `manager reading employee payslip ${id}${suffix}`).toContain(r.status());
      }
    }
    const exp = await (await emp.api.get('/me/expenses')).json();
    for (const e of (exp.data ?? []).slice(0, 5)) {
      expect([403, 404]).toContain((await mgr.api.get(`/me/expenses/${e.id}`)).status());
      expect([403, 404]).toContain((await mgr.api.post(`/me/expenses/${e.id}/withdraw`)).status());
    }
  });

  test('manager can only see own reports (team endpoints scoped)', async () => {
    severity('High');
    const mgr = await actor('manager');
    const emp = await actor('employee');
    const team = await (await mgr.api.get('/team')).json();
    const ids = new Set((team.data ?? []).map((x: { id: string }) => x.id));
    // a manager must not read summaries of people outside their team
    const dir = await (await emp.api.get('/directory', { params: { limit: 50 } })).json();
    const outsiders = (dir.data ?? []).filter((x: { id: string }) => !ids.has(x.id)).slice(0, 5);
    for (const o of outsiders) expect([403, 404], `/team/${o.id}/summary`).toContain((await mgr.api.get(`/team/${o.id}/summary`)).status());
  });

  test('aggregate endpoints and counts do not include other tenants (dashboard, search, directory)', async () => {
    severity('Critical');
    const acme = await actor('other_tenant_admin');
    const prev = acme.api.tenant; acme.api.tenant = 'acme';
    const dash = await acme.api.get('/admin/dashboard');
    if (dash.ok()) expect(JSON.stringify(await dash.json())).not.toMatch(/268\b/);
    const dir = await acme.api.get('/directory', { params: { limit: 100 } });
    if (dir.ok()) expect(((await dir.json()).data ?? []).length).toBeLessThanOrEqual(12);
    const s = await acme.api.get('/search', { params: { q: 'a' } });
    if (s.ok()) expect(JSON.stringify(await s.json())).not.toMatch(/@cray\.test/);
    acme.api.tenant = prev;
  });

  test('object ids in the contract paths: every {id} route returns 404/403 (never 200/500) for a random uuid with an admin token', async () => {
    severity('Medium');
    const hr = await actor('hr_admin');
    const routes = parseContract().filter((r) => r.method === 'GET' && r.path.includes('{') && r.guard.kind === 'admin').slice(0, 80);
    const bad: string[] = [];
    for (const r of routes) {
      const res = await send(hr.api, 'GET', materialize(r.path));
      if (res.status() === 200 || res.status() >= 500) bad.push(`${r.path} -> ${res.status()}`);
    }
    expect(bad, bad.join('\n')).toEqual([]);
  });
});

test.describe('Department hierarchy: tenant isolation of the tree endpoints', () => {
  test('tenant B cannot read, move, reparent under, delete or reassign into tenant A departments', async () => {
    severity('Critical', 'ARCHITECTURE 1b isolation hard gate; OWASP A01:2025; departments are hierarchical (parent_id, reassign_to)');
    const owner = await actor('tenant_owner');
    const other = await actor('other_tenant_admin');
    const list = await owner.api.get('/admin/departments', { params: { limit: 50 } });
    test.skip(!list.ok(), `departments list not available (${list.status()})`);
    const crayIds: string[] = ((await list.json()).data ?? []).map((x: { id: string }) => x.id).filter(Boolean).slice(0, 10);
    test.skip(crayIds.length < 2, 'need at least two departments');
    other.api.tenant = 'acme';
    const acmeList = await other.api.get('/admin/departments', { params: { limit: 50 } });
    const acmeIds: string[] = ((await acmeList.json()).data ?? []).map((x: { id: string }) => x.id);
    for (const id of crayIds) expect(acmeIds, 'acme list must not contain a cray department').not.toContain(id);

    const leaks: string[] = [];
    const deny = (label: string, status: number) => { if (![401, 403, 404, 409, 422].includes(status)) leaks.push(`${label} -> ${status}`); };
    for (const tenant of ['cray', 'acme'] as const) {
      const prev: string | null = other.api.tenant; other.api.tenant = tenant;
      for (const id of crayIds) {
        deny(`[${tenant}] GET /admin/departments/${id}`, (await send(other.api, 'GET', `/admin/departments/${id}`)).status());
        deny(`[${tenant}] PATCH /admin/departments/${id}`, (await send(other.api, 'PATCH', `/admin/departments/${id}`, { data: { name: 'pwned' }, headers: idem() })).status());
        deny(`[${tenant}] DELETE /admin/departments/${id}`, (await send(other.api, 'DELETE', `/admin/departments/${id}`, { headers: idem() })).status());
        deny(`[${tenant}] GET /admin/departments/tree?root_id=${id}`, (await send(other.api, 'GET', `/admin/departments/tree?root_id=${id}`)).status());
        const pl = await send(other.api, 'GET', `/admin/departments?parent_id=${id}`);
        if (pl.status() === 200 && ((await pl.json()).data ?? []).length > 0) leaks.push(`[${tenant}] GET /admin/departments?parent_id=${id} returned rows`);
        else if (pl.status() !== 200) deny(`[${tenant}] GET /admin/departments?parent_id=${id}`, pl.status());
      }
      other.api.tenant = prev;
    }
    // the foreign ids must never be accepted as a parent, a reassign target or a root by a tenant B request, and never reveal content
    const mine = await other.api.post('/admin/departments', { name: 'IDOR probe ' + Date.now(), code: 'IDOR' + Math.floor(Math.random() * 1e6), parent_id: crayIds[0] });
    expect([404, 422], `acme create under a cray parent: ${await mine.text()}`).toContain(mine.status());
    const own = await other.api.post('/admin/departments', { name: 'IDOR own ' + Date.now(), code: 'IDORO' + Math.floor(Math.random() * 1e6) });
    expect(own.status(), await own.text()).toBe(201);
    const ownId = (await own.json()).data.id as string;
    const mv = await other.api.patch(`/admin/departments/${ownId}`, { parent_id: crayIds[1] });
    expect([404, 422], `acme move under a cray parent: ${await mv.text()}`).toContain(mv.status());
    const rs = await send(other.api, 'DELETE', `/admin/departments/${ownId}?reassign_to=${crayIds[1]}`, { headers: idem() });
    expect([404, 409, 422, 204], 'reassign_to a foreign department must not move anything across tenants').toContain(rs.status());
    const rs2 = await send(other.api, 'GET', `/admin/departments/tree?root_id=${crayIds[0]}`);
    expect([404, 422]).toContain(rs2.status());
    expect(await rs2.text()).not.toMatch(/Finance|Engineering/);
    // tidy up (the department may already be gone when the reassign probe succeeded within the tenant)
    await send(other.api, 'DELETE', `/admin/departments/${ownId}`, { headers: idem() });
    // cray data is untouched
    const after = await owner.api.get('/admin/departments', { params: { limit: 200 } });
    const names = ((await after.json()).data ?? []).map((x: { name: string }) => x.name);
    expect(names).not.toContain('pwned');
    other.api.tenant = 'cray';
    expect(leaks, leaks.join('\n')).toEqual([]);
  });

  test('departments in the tree and list never expose another tenant through counts or paths', async () => {
    severity('High', 'OWASP A01:2025; counts and paths are computed under RLS');
    const owner = await actor('tenant_owner');
    const other = await actor('other_tenant_admin');
    const marker = 'Cray only ' + Date.now();
    const made = await owner.api.post('/admin/departments', { name: marker, code: 'CO' + Math.floor(Math.random() * 1e6) });
    expect(made.status(), await made.text()).toBe(201);
    const id = (await made.json()).data.id as string;
    try {
      other.api.tenant = 'acme';
      const t = await other.api.get('/admin/departments/tree', { params: { q: 'Cray only' } });
      const l = await other.api.get('/admin/departments', { params: { q: 'Cray only', limit: 200 } });
      other.api.tenant = 'cray';
      for (const r of [t, l]) {
        test.skip(!r.ok(), `endpoint not available (${r.status()})`);
        const body = await r.text();
        expect(body).not.toContain(marker);
        expect(body).not.toContain(id);
      }
      const mine = await owner.api.get('/admin/departments/tree', { params: { q: 'Cray only' } });
      expect(await mine.text()).toContain(marker);
    } finally {
      other.api.tenant = 'cray';
      await owner.api.del(`/admin/departments/${id}`, { headers: idem() });
    }
  });
});
