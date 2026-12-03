import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

interface Policy {
  id: string;
  title: string;
  owner: string;
  version: string;
  status: string;
  acknowledged_pct?: number;
  requires_acknowledgement: boolean;
  body?: string;
}
const policies: Policy[] = [
  {
    id: 'po-1',
    title: 'Anti-money laundering policy',
    owner: 'Compliance',
    version: 'v7.0',
    status: 'published',
    acknowledged_pct: 41,
    requires_acknowledgement: true,
    body: 'AML text',
  },
  {
    id: 'po-2',
    title: 'Travel and expense policy',
    owner: 'Finance',
    version: 'v2.6',
    status: 'draft',
    requires_acknowledgement: false,
  },
];

interface News {
  id: string;
  title: string;
  summary: string;
  status: string;
  pinned: boolean;
}
const news: News[] = [
  { id: 'n-1', title: 'Q4 town hall', summary: 'Join us Friday', status: 'published', pinned: true },
  { id: 'n-2', title: 'New office in Accra', summary: 'Coming 2027', status: 'draft', pinned: false },
];

export const contentHandlers = [
  http.get(`${API}/admin/policies`, ({ request }) => {
    const u = new URL(request.url);
    const q = (u.searchParams.get('q') ?? '').toLowerCase();
    const st = u.searchParams.get('status');
    return mockPage(
      policies.filter((p) => (!q || p.title.toLowerCase().includes(q)) && (!st || p.status === st)),
    );
  }),
  http.post(`${API}/admin/policies`, async ({ request }) => {
    const b = (await request.json()) as Partial<Policy> & { publish?: boolean };
    if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
    const p: Policy = {
      id: mockId('po'),
      title: b.title,
      owner: b.owner ?? '',
      version: 'v1.0',
      status: b.publish ? 'published' : 'draft',
      requires_acknowledgement: !!b.requires_acknowledgement,
    };
    policies.unshift(p);
    return HttpResponse.json({ data: p }, { status: 201 });
  }),
  http.post(`${API}/admin/policies/:id/file`, () => HttpResponse.json({ ok: true }, { status: 201 })),
  http.get(`${API}/admin/policies/:id/acknowledgements`, () =>
    mockPage([
      {
        id: 'a1',
        employee_name: 'Kwame Mensah',
        department: 'Engineering',
        acknowledged_at: '2026-12-01T09:00:00Z',
      },
      { id: 'a2', employee_name: 'Tunde Bello', department: 'Operations', acknowledged_at: null },
    ]),
  ),
  http.get(`${API}/admin/policies/:id`, ({ params }) => {
    const p = policies.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Policy not found');
    return HttpResponse.json({
      data: {
        ...p,
        versions: [
          {
            version: p.version,
            published_at: '2026-10-01T00:00:00Z',
            change_note: 'Annual review',
            author: 'Amina Okafor',
          },
        ],
      },
    });
  }),
  http.patch(`${API}/admin/policies/:id`, async ({ params, request }) => {
    const p = policies.find((x) => x.id === params.id);
    if (!p) return mockErr(404, 'not_found', 'Policy not found');
    const b = (await request.json()) as Partial<Policy> & { publish?: boolean };
    Object.assign(p, { title: b.title ?? p.title });
    if (b.publish) {
      p.status = 'published';
      p.version = 'v8.0';
    }
    return HttpResponse.json({ data: p });
  }),

  http.get(`${API}/admin/news`, ({ request }) => {
    const st = new URL(request.url).searchParams.get('status');
    return mockPage(news.filter((n) => !st || n.status === st));
  }),
  http.post(`${API}/admin/news`, async ({ request }) => {
    const b = (await request.json()) as Partial<News>;
    if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
    const n: News = {
      id: mockId('n'),
      title: b.title,
      summary: b.summary ?? '',
      status: b.status ?? 'draft',
      pinned: !!b.pinned,
    };
    news.unshift(n);
    return HttpResponse.json({ data: n }, { status: 201 });
  }),
  http.patch(`${API}/admin/news/:id`, async ({ params, request }) => {
    const n = news.find((x) => x.id === params.id);
    if (!n) return mockErr(404, 'not_found', 'Not found');
    Object.assign(n, await request.json());
    return HttpResponse.json({ data: n });
  }),
  http.delete(`${API}/admin/news/:id`, ({ params }) => {
    const i = news.findIndex((x) => x.id === params.id);
    if (i >= 0) news.splice(i, 1);
    return new HttpResponse(null, { status: 204 });
  }),
];
