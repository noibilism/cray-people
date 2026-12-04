import { http, HttpResponse } from 'msw';
import { API, mockErr } from './ops-util';

type State = 'not_linked' | 'pending' | 'active' | 'suspended' | 'deleted';
interface MyApp {
  provider: string;
  name: string;
  available: boolean;
  link_mode: 'email' | 'handle';
  state: State;
  external_id: string | null;
  linked_at: string | null;
}

const seedMine = (): MyApp[] => [
  {
    provider: 'google_workspace',
    name: 'Google Workspace',
    available: true,
    link_mode: 'email',
    state: 'active',
    external_id: 'amara@cray.test',
    linked_at: '2026-12-01T09:00:00Z',
  },
  {
    provider: 'slack',
    name: 'Slack',
    available: true,
    link_mode: 'email',
    state: 'not_linked',
    external_id: null,
    linked_at: null,
  },
  {
    provider: 'jira',
    name: 'Jira and Confluence',
    available: true,
    link_mode: 'email',
    state: 'active',
    external_id: 'amara@cray.test',
    linked_at: '2026-12-01T09:00:00Z',
  },
  {
    provider: 'github',
    name: 'GitHub',
    available: true,
    link_mode: 'handle',
    state: 'not_linked',
    external_id: null,
    linked_at: null,
  },
  {
    provider: 'microsoft_365',
    name: 'Microsoft 365',
    available: false,
    link_mode: 'email',
    state: 'not_linked',
    external_id: null,
    linked_at: null,
  },
];
let mine = seedMine();

interface Acct {
  id: string;
  provider: string;
  name: string;
  state: State;
  external_id: string | null;
  last_action_at: string | null;
  handle?: string;
  profile_url?: string;
}
const seedAccounts = (): Acct[] => [
  {
    id: 'acc-1',
    provider: 'google_workspace',
    name: 'Google Workspace',
    state: 'active',
    external_id: 'daniel@cray.test',
    last_action_at: '2026-12-02T10:00:00Z',
  },
  {
    id: 'acc-2',
    provider: 'slack',
    name: 'Slack',
    state: 'active',
    external_id: 'U02DANIEL',
    last_action_at: '2026-12-02T10:00:00Z',
  },
  {
    id: 'acc-3',
    provider: 'github',
    name: 'GitHub',
    state: 'pending',
    external_id: 'dasante',
    last_action_at: null,
    handle: 'dasante',
    profile_url: 'https://github.com/dasante',
  },
  {
    id: 'acc-4',
    provider: 'jira',
    name: 'Jira and Confluence',
    state: 'suspended',
    external_id: 'daniel@cray.test',
    last_action_at: '2026-12-03T08:00:00Z',
  },
];
let accounts = seedAccounts();

const seedCoverage = () => [
  {
    provider: 'google_workspace',
    name: 'Google Workspace',
    link_mode: 'email',
    active: 40,
    pending: 0,
    not_linked: 2,
    total: 42,
  },
  {
    provider: 'github',
    name: 'GitHub',
    link_mode: 'handle',
    active: 10,
    pending: 3,
    not_linked: 29,
    total: 42,
  },
];
let coverage = seedCoverage();

export function resetAppLinkingMock() {
  mine = seedMine();
  accounts = seedAccounts();
  coverage = seedCoverage();
}

export const appLinkingHandlers = [
  http.get(`${API}/me/apps`, () => HttpResponse.json({ data: mine.filter((a) => a.available) })),
  http.post(`${API}/me/apps/:provider/link`, async ({ params, request }) => {
    const a = mine.find((x) => x.provider === params.provider);
    if (!a || !a.available)
      return mockErr(409, 'app_not_connected', 'This app is not connected for your company yet');
    const b = (await request.json().catch(() => ({}))) as { handle?: string };
    if (a.link_mode === 'handle') {
      if (!b.handle)
        return mockErr(422, 'validation_failed', 'Invalid', { fields: { handle: 'is required' } });
      Object.assign(a, { state: 'pending', external_id: b.handle, linked_at: '2026-12-04T09:00:00Z' });
    } else {
      Object.assign(a, {
        state: 'active',
        external_id: 'amara@cray.test',
        linked_at: '2026-12-04T09:00:00Z',
      });
    }
    return HttpResponse.json({ data: a });
  }),

  http.get(`${API}/admin/integrations/coverage`, () => HttpResponse.json({ data: coverage })),
  http.post(`${API}/admin/integrations/link-existing`, async ({ request }) => {
    const b = (await request.json()) as { dry_run?: boolean };
    const rows = [
      { employee_id: 'p-1', name: 'Amara Okafor', provider: 'google_workspace', result: 'linked' },
      { employee_id: 'p-2', name: 'Daniel Asante', provider: 'google_workspace', result: 'already' },
      { employee_id: 'p-3', name: 'Tunde Bello', provider: 'google_workspace', result: 'not_found' },
      { employee_id: 'p-1', name: 'Amara Okafor', provider: 'github', result: 'unsupported' },
    ];
    if (!b.dry_run) {
      const g = coverage.find((c) => c.provider === 'google_workspace');
      if (g) Object.assign(g, { active: g.active + 1, not_linked: Math.max(0, g.not_linked - 1) });
    }
    return HttpResponse.json({
      data: rows,
      summary: {
        dry_run: b.dry_run === true,
        employees: 3,
        truncated: false,
        linked: 1,
        already: 1,
        not_found: 1,
        unsupported: 1,
        error: 0,
      },
    });
  }),
  http.post(`${API}/admin/integrations/link-invites`, () =>
    HttpResponse.json({
      invited: 31,
      skipped: 4,
      reasons: { no_user: 2, nothing_to_link: 1, recently_invited: 1 },
    }),
  ),
  http.post(`${API}/admin/integrations/accounts/:id/:decision`, async ({ params, request }) => {
    const a = accounts.find((x) => x.id === params.id);
    if (!a) return mockErr(404, 'not_found', 'Account not found');
    if (params.decision === 'reject') {
      accounts = accounts.filter((x) => x.id !== a.id);
      return new HttpResponse(null, { status: 204 });
    }
    const b = (await request.json().catch(() => ({}))) as { handle?: string };
    if (!b.handle) return mockErr(422, 'validation_failed', 'Invalid', { fields: { handle: 'is required' } });
    if (b.handle !== a.handle)
      return mockErr(
        409,
        'handle_changed',
        'The username is not the one you reviewed. Reload the person and check it again',
      );
    a.state = 'active';
    return HttpResponse.json({ data: a });
  }),
  http.get(`${API}/admin/people/:id/accounts`, () => HttpResponse.json({ data: accounts })),
  http.post(`${API}/admin/people/:id/accounts/:provider/disable`, async ({ params, request }) => {
    const a = accounts.find((x) => x.provider === params.provider);
    if (!a) return mockErr(404, 'not_found', 'Account not found');
    const b = (await request.json().catch(() => ({}))) as { confirm?: boolean };
    if (b.confirm !== true)
      return mockErr(422, 'validation_failed', 'Invalid', { fields: { confirm: 'must be true' } });
    a.state = 'suspended';
    return HttpResponse.json({
      data: { id: 'act-1', action: 'suspend', trigger: 'manual', status: 'queued' },
    });
  }),
];
