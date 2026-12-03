import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

interface Asset {
  id: string;
  asset_tag: string;
  model: string;
  type: string;
  status: string;
  condition: string;
  assignee_name?: string;
}
const assets: Asset[] = [
  {
    id: 'as-1',
    asset_tag: 'CRY-LT-0418',
    model: 'MacBook Pro 14',
    type: 'laptop',
    status: 'ack_pending',
    condition: 'good',
    assignee_name: 'Kwame Mensah',
  },
  {
    id: 'as-2',
    asset_tag: 'CRY-LT-0450',
    model: 'Dell Latitude 7440',
    type: 'laptop',
    status: 'in_stock',
    condition: 'new',
  },
  {
    id: 'as-3',
    asset_tag: 'CRY-LT-0291',
    model: 'MacBook Air M2',
    type: 'laptop',
    status: 'in_repair',
    condition: 'damaged',
    assignee_name: 'Tunde Bello',
  },
];
interface Stocktake {
  id: string;
  name: string;
  status: string;
  counted: number;
  expected: number;
}
const stocktakes: Stocktake[] = [
  { id: 'st-1', name: 'Stocktake, Q4', status: 'in_progress', counted: 142, expected: 168 },
];

export const assetsHandlers = [
  http.get(`${API}/admin/assets/unreturned`, () =>
    mockPage([
      {
        id: 'ur-1',
        person: 'Ada Nwosu',
        department: 'Operations',
        devices: ['CRY-LT-0100', 'CRY-PH-0044'],
        left_on: '2026-11-20',
      },
    ]),
  ),
  http.get(`${API}/admin/assets/stocktakes`, () => mockPage(stocktakes)),
  http.post(`${API}/admin/assets/stocktakes`, async ({ request }) => {
    const b = (await request.json()) as { name?: string };
    const s = {
      id: mockId('st'),
      name: b.name ?? 'Stocktake',
      status: 'in_progress',
      counted: 0,
      expected: assets.length,
    };
    stocktakes.unshift(s);
    return HttpResponse.json({ data: s }, { status: 201 });
  }),
  http.post(`${API}/admin/assets/stocktakes/:id/scan`, async ({ request }) => {
    const b = (await request.json()) as { asset_tag: string };
    if (!assets.some((a) => a.asset_tag === b.asset_tag))
      return mockErr(404, 'not_found', 'No device with that tag');
    return HttpResponse.json({ ok: true });
  }),
  http.post(`${API}/admin/assets/stocktakes/:id/complete`, ({ params }) => {
    const s = stocktakes.find((x) => x.id === params.id);
    if (s) s.status = 'completed';
    return HttpResponse.json({ data: s });
  }),
  http.get(`${API}/admin/assets`, ({ request }) => {
    const u = new URL(request.url);
    const q = (u.searchParams.get('q') ?? '').toLowerCase();
    const st = u.searchParams.get('status');
    const rows = assets.filter(
      (a) => (!q || `${a.asset_tag} ${a.model}`.toLowerCase().includes(q)) && (!st || a.status === st),
    );
    return HttpResponse.json({
      data: rows,
      page: { total: rows.length },
      summary: { total: assets.length, assigned: 1, in_repair: 1, ack_pending: 1 },
    });
  }),
  http.post(`${API}/admin/assets`, async ({ request }) => {
    const b = (await request.json()) as Partial<Asset>;
    if (!b.asset_tag)
      return mockErr(422, 'validation_failed', 'Invalid', { fields: { asset_tag: 'is required' } });
    const a: Asset = {
      id: mockId('as'),
      asset_tag: b.asset_tag,
      model: b.model ?? '',
      type: b.type ?? 'laptop',
      status: 'in_stock',
      condition: b.condition ?? 'new',
    };
    assets.unshift(a);
    return HttpResponse.json({ data: a }, { status: 201 });
  }),
  http.post(`${API}/admin/assets/:id/:action`, async ({ params, request }) => {
    const a = assets.find((x) => x.id === params.id);
    if (!a) return mockErr(404, 'not_found', 'Device not found');
    const b = (await request.json().catch(() => ({}))) as { employee_id?: string };
    if (params.action === 'assign') {
      a.status = 'assigned';
      a.assignee_name = b.employee_id === 'u-tunde' ? 'Tunde Bello' : 'Kwame Mensah';
    } else if (params.action === 'return') {
      a.status = 'in_stock';
      delete a.assignee_name;
    } else a.status = 'retired';
    return HttpResponse.json({ data: a });
  }),
];
