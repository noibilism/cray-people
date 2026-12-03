import { http, HttpResponse } from 'msw';

const API = '*/api/v1';

interface MockPolicy {
  id: string;
  title: string;
  category: string;
  owner: string;
  version: string;
  updated_at: string;
  requires_acknowledgement: boolean;
  acknowledged_at: string | null;
  due_date?: string;
  body: string;
}

export const policies: MockPolicy[] = [
  {
    id: 'pol-coc',
    title: 'Code of conduct',
    category: 'People and conduct',
    owner: 'People and Culture',
    version: '4.2',
    updated_at: '2026-11-28T09:00:00Z',
    requires_acknowledgement: true,
    acknowledged_at: '2026-11-29T09:00:00Z',
    body: 'We act with integrity.\n\nWe treat colleagues and customers with respect.',
  },
  {
    id: 'pol-aml',
    title: 'Anti-money laundering policy',
    category: 'Compliance and risk',
    owner: 'Compliance',
    version: '7.0',
    updated_at: '2026-11-24T09:00:00Z',
    requires_acknowledgement: true,
    acknowledged_at: null,
    due_date: '2026-12-10',
    body: 'Every employee must report suspicious activity.\n\nEscalate to the MLRO within 24 hours.',
  },
  {
    id: 'pol-dev',
    title: 'Acceptable use of devices',
    category: 'IT and security',
    owner: 'IT and Security',
    version: '3.1',
    updated_at: '2026-11-19T09:00:00Z',
    requires_acknowledgement: false,
    acknowledged_at: null,
    body: 'Company devices are for work.',
  },
];

const publicOf = (p: MockPolicy) => {
  const { body, ...rest } = p;
  void body;
  return {
    ...rest,
    status: p.acknowledged_at ? 'acknowledged' : p.requires_acknowledgement ? 'pending' : 'none',
  };
};

export const policyHandlers = [
  http.get(`${API}/policies`, ({ request }) => {
    const u = new URL(request.url);
    const q = (u.searchParams.get('q') ?? '').toLowerCase();
    const cat = u.searchParams.get('category');
    const rows = policies.filter(
      (p) => (!q || p.title.toLowerCase().includes(q)) && (!cat || p.category === cat),
    );
    return HttpResponse.json({ data: rows.map(publicOf), page: { total: rows.length } });
  }),
  http.get(`${API}/policies/:id`, ({ params }) => {
    const p = policies.find((x) => x.id === params.id);
    if (!p)
      return HttpResponse.json(
        {
          error: { code: 'not_found', message: 'Policy not found', details: {}, request_id: 'req_mock_pol' },
        },
        { status: 404 },
      );
    return HttpResponse.json({
      data: {
        ...publicOf(p),
        body: p.body,
        versions: [
          { version: p.version, published_at: p.updated_at, summary: 'Current version' },
          { version: '1.0', published_at: '2025-01-10T09:00:00Z', summary: 'First published' },
        ],
      },
    });
  }),
  http.post(`${API}/policies/:id/acknowledge`, ({ params }) => {
    const p = policies.find((x) => x.id === params.id);
    if (!p)
      return HttpResponse.json(
        {
          error: { code: 'not_found', message: 'Policy not found', details: {}, request_id: 'req_mock_pol' },
        },
        { status: 404 },
      );
    if (p.acknowledged_at)
      return HttpResponse.json(
        {
          error: {
            code: 'conflict',
            message: 'Already acknowledged',
            details: {},
            request_id: 'req_mock_pol',
          },
        },
        { status: 409 },
      );
    p.acknowledged_at = new Date().toISOString();
    return new HttpResponse(null, { status: 204 });
  }),
];
