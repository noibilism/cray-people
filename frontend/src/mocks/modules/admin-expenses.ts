import { http, HttpResponse, type HttpHandler } from 'msw';

const API = '*/api/v1';
const err = (status: number, code: string, message: string, details: Record<string, unknown> = {}) =>
  HttpResponse.json({ error: { code, message, details, request_id: 'req_mock_expenses' } }, { status });

export function createAdminExpenseHandlers(): HttpHandler[] {
  const claims: Record<string, unknown>[] = [
    {
      id: 'x1',
      employee_name: 'Kwame Mensah',
      department: 'Engineering',
      category: 'meals',
      category_name: 'Meals',
      merchant: 'Radisson Blu, Lagos',
      description: 'Team dinner',
      amount_minor: 8650000,
      currency: 'NGN',
      date: '2026-11-28',
      status: 'manager_approved',
      flags: ['alcohol'],
      receipts_count: 1,
    },
    {
      id: 'x2',
      employee_name: 'Wanjiru Kamau',
      department: 'Customer care',
      category: 'travel',
      category_name: 'Travel',
      merchant: 'Uber',
      description: 'Airport ride',
      amount_minor: 1420000,
      currency: 'NGN',
      date: '2026-11-29',
      status: 'manager_approved',
      flags: [],
      receipts_count: 1,
    },
    {
      id: 'x3',
      employee_name: 'Esi Adjei',
      department: 'Compliance',
      category: 'training',
      category_name: 'Training',
      merchant: 'Conference fee',
      description: 'AML summit',
      amount_minor: 24000000,
      currency: 'NGN',
      date: '2026-11-20',
      status: 'manager_approved',
      flags: ['over_limit', 'duplicate'],
      receipts_count: 0,
    },
    {
      id: 'x4',
      employee_name: 'Tunde Bello',
      department: 'Operations',
      category: 'meals',
      category_name: 'Meals',
      merchant: 'Shoprite',
      description: 'Office snacks',
      amount_minor: 3275000,
      currency: 'NGN',
      date: '2026-11-25',
      status: 'approved',
      flags: [],
      receipts_count: 1,
    },
  ];
  const categories: Record<string, unknown>[] = [
    { id: 'c1', code: 'MEAL', name: 'Meals', gl_code: '6100', active: true },
    { id: 'c2', code: 'TRAV', name: 'Travel', gl_code: '6200', active: true },
  ];
  let policy: Record<string, unknown> = {
    currency: 'NGN',
    receipt_required_above_minor: 500000,
    submission_window_days: 30,
    limits: [
      { category: 'meals', category_name: 'Meals', per_claim_minor: 2000000, per_month_minor: 10000000 },
      { category: 'travel', category_name: 'Travel', per_claim_minor: 5000000, per_month_minor: null },
    ],
  };
  const find = (id: unknown) => claims.find((c) => c.id === id);
  return [
    http.get(`${API}/admin/expenses/stats`, () =>
      HttpResponse.json({
        currency: 'NGN',
        by_category: [
          { category: 'meals', name: 'Meals', total_minor: 120000000, count: 40 },
          { category: 'travel', name: 'Travel', total_minor: 80000000, count: 22 },
        ],
        by_month: [
          { month: '2026-10', total_minor: 90000000 },
          { month: '2026-11', total_minor: 110000000 },
        ],
        summary: {
          pending_count: 3,
          pending_minor: 34070000,
          flagged_count: 2,
          approved_unpaid_minor: 3275000,
          paid_month_minor: 340000000,
          paid_month_count: 112,
        },
      }),
    ),
    http.get(`${API}/admin/expenses/policy`, () => HttpResponse.json({ data: policy })),
    http.patch(`${API}/admin/expenses/policy`, async ({ request }) => {
      const b = (await request.json()) as Record<string, unknown>;
      policy = { ...policy, ...b };
      return HttpResponse.json({ data: policy });
    }),
    http.get(`${API}/admin/expenses/categories`, () =>
      HttpResponse.json({ data: categories, page: { total: categories.length } }),
    ),
    http.post(`${API}/admin/expenses/categories`, async ({ request }) => {
      const b = (await request.json()) as { name?: string };
      if (!b.name) return err(422, 'validation_failed', 'Invalid', { fields: { name: 'Name is required' } });
      const c = { id: `c${categories.length + 1}`, active: true, ...b };
      categories.push(c);
      return HttpResponse.json({ data: c }, { status: 201 });
    }),
    http.get(`${API}/admin/expenses`, ({ request }) => {
      const u = new URL(request.url).searchParams;
      let data = claims.slice();
      const flag = u.get('flag');
      if (flag) data = data.filter((c) => (c.flags as string[]).includes(flag));
      const st = u.get('status');
      if (st)
        data = data.filter((c) => (st === 'pending' ? c.status === 'manager_approved' : c.status === st));
      const q = (u.get('q') ?? '').toLowerCase();
      if (q) data = data.filter((c) => `${c.employee_name} ${c.merchant}`.toLowerCase().includes(q));
      return HttpResponse.json({ data, page: { total: data.length, next_cursor: null } });
    }),
    http.post(`${API}/admin/expenses/batch-pay`, async ({ request }) => {
      const b = (await request.json()) as { ids?: string[] };
      for (const id of b.ids ?? []) {
        const c = find(id);
        if (c && c.status === 'approved') c.status = 'paid';
      }
      return HttpResponse.json({ data: { paid: b.ids?.length ?? 0 } });
    }),
    http.post(`${API}/admin/expenses/:id/approve`, ({ params }) => {
      const c = find(params.id);
      if (!c) return err(404, 'not_found', 'Claim not found');
      c.status = 'approved';
      return HttpResponse.json({ data: c });
    }),
    http.post(`${API}/admin/expenses/:id/reject`, async ({ params, request }) => {
      const c = find(params.id);
      const b = (await request.json()) as { reason?: string };
      if (!c) return err(404, 'not_found', 'Claim not found');
      if (!b.reason)
        return err(422, 'validation_failed', 'Reason required', { fields: { reason: 'Reason is required' } });
      c.status = 'rejected';
      return HttpResponse.json({ data: c });
    }),
    http.post(`${API}/admin/expenses/:id/request-info`, ({ params }) => {
      const c = find(params.id);
      if (!c) return err(404, 'not_found', 'Claim not found');
      c.status = 'info_requested';
      return HttpResponse.json({ data: c });
    }),
  ];
}

export const adminExpenseHandlers = createAdminExpenseHandlers();
