import { http, HttpResponse, type HttpHandler } from 'msw';

const API = '*/api/v1';
const err = (status: number, code: string, message: string, details: Record<string, unknown> = {}) =>
  HttpResponse.json({ error: { code, message, details, request_id: 'req_mock_benefits' } }, { status });

export function createBenefitsHandlers(): HttpHandler[] {
  const providers = [
    {
      id: 'pr-1',
      name: 'Hygeia HMO',
      type: 'hmo',
      contact_email: 'care@hygeia.test',
      phone: '+2348000000001',
      plans_count: 2,
      enrolled_count: 155,
    },
    {
      id: 'pr-2',
      name: 'AXA Mansard',
      type: 'hmo',
      contact_email: 'hello@axa.test',
      phone: '+2348000000002',
      plans_count: 2,
      enrolled_count: 93,
    },
  ];
  const plans: Record<string, unknown>[] = [
    {
      id: 'pl-1',
      name: 'Basic family',
      provider_id: 'pr-1',
      provider_name: 'Hygeia HMO',
      currency: 'NGN',
      premium_minor: 650000,
      employer_premium_minor: 4000000,
      enrolled_count: 58,
      active: true,
    },
    {
      id: 'pl-2',
      name: 'Silver family',
      provider_id: 'pr-1',
      provider_name: 'Hygeia HMO',
      currency: 'NGN',
      premium_minor: 1200000,
      employer_premium_minor: 5800000,
      enrolled_count: 97,
      active: true,
    },
    {
      id: 'pl-3',
      name: 'Gold family',
      provider_id: 'pr-2',
      provider_name: 'AXA Mansard',
      currency: 'NGN',
      premium_minor: 1850000,
      employer_premium_minor: 7400000,
      enrolled_count: 84,
      active: true,
    },
  ];
  const enrolments = [
    {
      id: 'en-1',
      employee_name: 'Kwame Mensah',
      department: 'Engineering',
      plan_id: 'pl-3',
      plan_name: 'Gold family',
      provider_name: 'AXA Mansard',
      dependants_count: 3,
      documents_missing: 0,
      status: 'enrolled',
      effective_date: '2026-01-01',
    },
    {
      id: 'en-2',
      employee_name: 'Tunde Bello',
      department: 'Operations',
      plan_id: 'pl-1',
      plan_name: 'Basic family',
      provider_name: 'Hygeia HMO',
      dependants_count: 2,
      documents_missing: 1,
      status: 'needs_documents',
      effective_date: '2026-01-01',
    },
    {
      id: 'en-3',
      employee_name: 'Esi Adjei',
      department: 'Compliance',
      plan_id: 'pl-2',
      plan_name: 'Silver family',
      provider_name: 'Hygeia HMO',
      dependants_count: 0,
      documents_missing: 0,
      status: 'pending',
      effective_date: '2026-02-01',
    },
  ];
  let open: Record<string, unknown> | null = null;
  return [
    http.get(`${API}/admin/benefits/providers`, () =>
      HttpResponse.json({ data: providers, page: { total: providers.length } }),
    ),
    http.post(`${API}/admin/benefits/providers`, async ({ request }) => {
      const b = (await request.json()) as { name?: string };
      if (!b.name) return err(422, 'validation_failed', 'Invalid', { fields: { name: 'Name is required' } });
      const p = {
        id: `pr-${providers.length + 1}`,
        plans_count: 0,
        enrolled_count: 0,
        ...b,
      } as (typeof providers)[number];
      providers.push(p);
      return HttpResponse.json({ data: p }, { status: 201 });
    }),
    http.get(`${API}/admin/benefits/plans`, () =>
      HttpResponse.json({ data: plans, page: { total: plans.length } }),
    ),
    http.post(`${API}/admin/benefits/plans`, async ({ request }) => {
      const b = (await request.json()) as { name?: string; provider_id?: string };
      if (!b.name) return err(422, 'validation_failed', 'Invalid', { fields: { name: 'Name is required' } });
      const p = {
        id: `pl-${plans.length + 1}`,
        enrolled_count: 0,
        active: true,
        provider_name: providers.find((x) => x.id === b.provider_id)?.name,
        ...b,
      };
      plans.push(p);
      return HttpResponse.json({ data: p }, { status: 201 });
    }),
    http.patch(`${API}/admin/benefits/plans/:id`, async ({ params, request }) => {
      const i = plans.findIndex((p) => p.id === params.id);
      if (i < 0) return err(404, 'not_found', 'Plan not found');
      plans[i] = { ...plans[i], ...((await request.json()) as object) };
      return HttpResponse.json({ data: plans[i] });
    }),
    http.get(`${API}/admin/benefits/enrolments`, ({ request }) => {
      const u = new URL(request.url).searchParams;
      const q = (u.get('q') ?? '').toLowerCase();
      let data = enrolments.filter((e) => e.employee_name.toLowerCase().includes(q));
      if (u.get('plan')) data = data.filter((e) => e.plan_id === u.get('plan'));
      if (u.get('status')) data = data.filter((e) => e.status === u.get('status'));
      return HttpResponse.json({ data, page: { total: data.length } });
    }),
    http.get(`${API}/admin/benefits/premiums`, () =>
      HttpResponse.json({
        data: [
          {
            provider_name: 'Hygeia HMO',
            plan_name: 'Basic family',
            enrolled_count: 58,
            employee_total_minor: 37700000,
            employer_total_minor: 232000000,
            total_minor: 269700000,
            currency: 'NGN',
          },
          {
            provider_name: 'AXA Mansard',
            plan_name: 'Gold family',
            enrolled_count: 84,
            employee_total_minor: 155400000,
            employer_total_minor: 621600000,
            total_minor: 777000000,
            currency: 'NGN',
          },
        ],
        summary: {
          total_minor: 1046700000,
          employer_minor: 853600000,
          employee_minor: 193100000,
          currency: 'NGN',
        },
      }),
    ),
    http.get(`${API}/admin/benefits/open-enrolment`, () =>
      open ? HttpResponse.json({ data: open }) : err(404, 'not_found', 'None open'),
    ),
    http.post(`${API}/admin/benefits/open-enrolment`, async ({ request }) => {
      const b = (await request.json()) as { name?: string };
      open = {
        id: 'oe-1',
        status: 'open',
        enrolled_pct: 0,
        dependants_verified_pct: 0,
        not_chosen_count: 248,
        ...b,
      };
      return HttpResponse.json({ data: open }, { status: 201 });
    }),
  ];
}

export const adminBenefitsHandlers = createBenefitsHandlers();
