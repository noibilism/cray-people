import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

interface App {
  provider: string;
  status: string;
  simulated?: boolean;
  last_sync_at?: string;
  failures?: number;
}
const apps: App[] = [
  { provider: 'google_workspace', status: 'connected', last_sync_at: '2026-12-03T08:00:00Z' },
  { provider: 'gitlab', status: 'expired', failures: 3 },
  { provider: 'slack', status: 'disconnected' },
];
const secrets = new Map<string, string>();

interface Pack {
  id: string;
  name: string;
  department?: string;
  apps: { provider: string; grants?: string; approval_required?: boolean }[];
  people_count?: number;
  baseline?: boolean;
}
const packs: Pack[] = [
  {
    id: 'pk-0',
    name: 'Everyone (baseline)',
    baseline: true,
    people_count: 268,
    apps: [{ provider: 'slack' }, { provider: 'google_workspace' }],
  },
  {
    id: 'pk-1',
    name: 'Engineering',
    department: 'Engineering',
    people_count: 41,
    apps: [
      { provider: 'github', grants: 'Org cray-finance' },
      { provider: 'aws_iam', grants: 'ReadOnly', approval_required: true },
    ],
  },
];

interface Act {
  id: string;
  at: string;
  person: string;
  provider: string;
  detail: string;
  status: string;
}
const acts: Act[] = [
  {
    id: 'ac-1',
    at: '2026-12-03T09:14:00Z',
    person: 'Daniel Asante',
    provider: 'github',
    detail: 'Invite sent to org cray-finance',
    status: 'done',
  },
  {
    id: 'ac-2',
    at: '2026-12-03T09:13:00Z',
    person: 'Daniel Asante',
    provider: 'gitlab',
    detail: 'Token expired. Could not add to group',
    status: 'failed',
  },
];
const tasks = [
  {
    id: 'mt-1',
    title: 'Add agent seat',
    provider: 'zoom',
    person: 'Daniel Asante',
    status: 'open',
    due_date: '2026-12-10',
  },
];

export const integrationsHandlers = [
  http.get(`${API}/admin/integrations/apps`, () =>
    HttpResponse.json({
      data: apps,
      summary: { accounts_managed: 3412, provisioned_this_month: 27, failures: 3 },
    }),
  ),
  http.post(`${API}/admin/integrations/apps/:p/connect`, async ({ params, request }) => {
    const b = (await request.json()) as { token?: string };
    if (!b.token) return mockErr(422, 'validation_failed', 'Invalid', { fields: { token: 'is required' } });
    secrets.set(String(params.p), b.token);
    const a = apps.find((x) => x.provider === params.p);
    if (a) Object.assign(a, { status: 'connected', simulated: true, failures: 0 });
    else apps.push({ provider: String(params.p), status: 'connected', simulated: true });
    // Never echo the secret back.
    return HttpResponse.json({ data: { provider: params.p, status: 'connected', simulated: true } });
  }),
  http.post(`${API}/admin/integrations/apps/:p/test`, ({ params }) =>
    params.p === 'gitlab'
      ? HttpResponse.json({ ok: false, message: 'Token expired' })
      : HttpResponse.json({ ok: true, message: 'Simulated adapter reachable' }),
  ),
  http.post(`${API}/admin/integrations/apps/:p/disconnect`, ({ params }) => {
    const a = apps.find((x) => x.provider === params.p);
    if (a) {
      a.status = 'disconnected';
      delete a.simulated;
    }
    return HttpResponse.json({ ok: true });
  }),
  http.get(`${API}/admin/integrations/access-packs`, () => mockPage(packs)),
  http.post(`${API}/admin/integrations/access-packs`, async ({ request }) => {
    const b = (await request.json()) as Partial<Pack>;
    if (!b.name) return mockErr(422, 'validation_failed', 'Invalid', { fields: { name: 'is required' } });
    const p: Pack = {
      id: mockId('pk'),
      name: b.name,
      apps: [],
      people_count: 0,
      ...(b.department ? { department: b.department } : {}),
    };
    packs.push(p);
    return HttpResponse.json({ data: p }, { status: 201 });
  }),
  http.patch(`${API}/admin/integrations/access-packs/:id`, async ({ params, request }) => {
    const p = packs.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Pack not found');
    Object.assign(p, await request.json());
    return HttpResponse.json({ data: p });
  }),
  http.get(`${API}/admin/integrations/activity`, ({ request }) => {
    const st = new URL(request.url).searchParams.get('status');
    return mockPage(acts.filter((a) => !st || a.status === st));
  }),
  http.post(`${API}/admin/integrations/activity/:id/retry`, ({ params }) => {
    const a = acts.find((x) => x.id === params.id);
    if (!a) return mockErr(404, 'not_found', 'Not found');
    a.status = 'queued';
    return HttpResponse.json({ data: a });
  }),
  http.get(`${API}/admin/integrations/manual-tasks`, () => mockPage(tasks)),
  http.post(`${API}/admin/integrations/manual-tasks`, async ({ request }) => {
    const b = (await request.json()) as { title: string; provider: string };
    const t = {
      id: mockId('mt'),
      title: b.title,
      provider: b.provider,
      person: '',
      status: 'open',
      due_date: '',
    };
    tasks.push(t);
    return HttpResponse.json({ data: t }, { status: 201 });
  }),
  http.post(`${API}/admin/integrations/manual-tasks/:id/complete`, ({ params }) => {
    const t = tasks.find((x) => x.id === params.id);
    if (t) t.status = 'done';
    return HttpResponse.json({ data: t });
  }),
];
