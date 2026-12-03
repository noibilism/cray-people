import { http, HttpResponse, type HttpHandler } from 'msw';

/** Employee self-service mocks: time off, payslips, benefits, expenses, devices, performance, surveys, learning. */
const API = '*/api/v1';
const err = (status: number, code: string, message: string, details: Record<string, unknown> = {}) =>
  HttpResponse.json({ error: { code, message, details, request_id: 'req_mock_ss' } }, { status });
const uid = () => Math.random().toString(36).slice(2, 10);
const isManager = (req: Request) => (req.headers.get('cookie') ?? '').includes('mock-amina');

const DAY = 86_400_000;
const ymd = (d: Date) => d.toISOString().slice(0, 10);
const inDays = (n: number) => ymd(new Date(Date.now() + n * DAY));
const ago = (n: number) => new Date(Date.now() - n * DAY).toISOString();

/* ---------------------------------------------------------------- state */
interface Leave {
  id: string;
  type: string;
  type_name: string;
  start: string;
  end: string;
  days: number;
  half_day?: string;
  reason: string;
  status: string;
  approver_name: string;
  employee_name: string;
}
interface Exp {
  id: string;
  category: string;
  category_name: string;
  amount_minor: number;
  currency: string;
  date: string;
  description: string;
  merchant?: string;
  status: string;
  flags: string[];
  receipt_count: number;
  employee_name: string;
  history: { action: string; at: string; by: string }[];
}
interface Dep {
  id: string;
  name: string;
  relationship: string;
  dob: string;
  document_status: string;
}

const seed = () => ({
  leave: [
    {
      id: 'l1',
      type: 'annual',
      type_name: 'Annual leave',
      start: inDays(-120),
      end: inDays(-116),
      days: 5,
      reason: 'Family trip',
      status: 'taken',
      approver_name: 'Olusayo Adeyemi',
      employee_name: 'Tunde Bello',
    },
    {
      id: 'l2',
      type: 'annual',
      type_name: 'Annual leave',
      start: inDays(20),
      end: inDays(21),
      days: 2,
      reason: 'Long weekend',
      status: 'pending',
      approver_name: 'Olusayo Adeyemi',
      employee_name: 'Tunde Bello',
    },
  ] as Leave[],
  team: [
    {
      id: 'tl1',
      type: 'annual',
      type_name: 'Annual leave',
      start: inDays(30),
      end: inDays(34),
      days: 5,
      reason: 'Wedding',
      status: 'pending',
      approver_name: 'You',
      employee_name: 'Ngozi Eze',
    },
  ] as Leave[],
  expenses: [
    {
      id: 'e1',
      category: 'travel',
      category_name: 'Travel and lodging',
      amount_minor: 1_420_000,
      currency: 'NGN',
      date: inDays(-12),
      description: 'Uber to client site',
      merchant: 'Uber',
      status: 'paid',
      flags: [],
      receipt_count: 1,
      employee_name: 'Tunde Bello',
      history: [
        { action: 'submitted', at: ago(12), by: 'Tunde Bello' },
        { action: 'approved', at: ago(10), by: 'Olusayo Adeyemi' },
        { action: 'paid', at: ago(5), by: 'Finance' },
      ],
    },
    {
      id: 'e2',
      category: 'meals',
      category_name: 'Meals and entertainment',
      amount_minor: 3_275_000,
      currency: 'NGN',
      date: inDays(-5),
      description: 'Team lunch',
      merchant: 'Shoprite',
      status: 'approved',
      flags: [],
      receipt_count: 1,
      employee_name: 'Tunde Bello',
      history: [
        { action: 'submitted', at: ago(5), by: 'Tunde Bello' },
        { action: 'approved', at: ago(3), by: 'Olusayo Adeyemi' },
      ],
    },
  ] as Exp[],
  teamExpenses: [
    {
      id: 'te1',
      category: 'travel',
      category_name: 'Travel and lodging',
      amount_minor: 8_650_000,
      currency: 'NGN',
      date: inDays(-3),
      description: 'Radisson Blu, 2 nights',
      status: 'submitted',
      flags: [],
      receipt_count: 1,
      employee_name: 'Ngozi Eze',
      history: [],
    },
  ] as Exp[],
  deps: [
    { id: 'd1', name: 'Kofi Bello', relationship: 'child', dob: '2018-05-01', document_status: 'verified' },
  ] as Dep[],
  enrolment: null as null | {
    plan_id: string;
    plan_name: string;
    status: string;
    effective_date: string;
    dependant_ids: string[];
  },
  devices: [
    {
      id: 'dv1',
      asset_tag: 'CRY-LT-0418',
      name: 'MacBook Pro 14',
      condition: 'good',
      issued_at: ago(141),
      acknowledged: false,
    },
    {
      id: 'dv2',
      asset_tag: 'CRY-PH-0302',
      name: 'iPhone 14',
      condition: 'fair',
      issued_at: ago(141),
      acknowledged: true,
    },
  ],
  goals: [
    {
      id: 'g1',
      title: 'Cut settlement failures to under 0.3%',
      target: 100,
      progress: 60,
      status: 'on_track',
      linked_to: 'reliable payouts',
    },
    {
      id: 'g2',
      title: 'Ship multi-currency wallet API',
      target: 100,
      progress: 30,
      status: 'at_risk',
      due_date: inDays(17),
    },
  ] as Record<string, unknown>[],
  feedback: [
    {
      id: 'f1',
      from_name: 'Olusayo Adeyemi',
      message: 'The retry logic you shipped saved us a bad weekend. Thank you.',
      created_at: ago(2),
    },
  ] as Record<string, unknown>[],
  surveyDone: new Set<string>(['s0']),
  enrolled: new Set<string>(['c2']),
  doneLessons: new Set<string>(),
  passed: new Set<string>(),
});
let S = seed();
export const resetSelfService = () => {
  S = seed();
};

const HOLIDAYS = [
  { id: 'h1', name: 'Independence Day', date: `${new Date().getUTCFullYear()}-10-01` },
  { id: 'h2', name: 'Christmas Day', date: `${new Date().getUTCFullYear()}-12-25` },
  { id: 'h3', name: 'Boxing Day', date: `${new Date().getUTCFullYear()}-12-26` },
  { id: 'h4', name: "New Year's Day", date: `${new Date().getUTCFullYear() + 1}-01-01` },
];

const workdays = (a: string, b: string) => {
  let n = 0;
  for (let d = new Date(a); ymd(d) <= b; d = new Date(d.getTime() + DAY))
    if (![0, 6].includes(d.getUTCDay())) n++;
  return n;
};

const PLANS = [
  {
    id: 'p1',
    name: 'Basic family',
    provider: 'Hygeia',
    currency: 'NGN',
    employee_premium_minor: 650_000,
    employer_premium_minor: 4_000_000,
    max_dependants: 4,
  },
  {
    id: 'p2',
    name: 'Silver family',
    provider: 'Hygeia',
    currency: 'NGN',
    employee_premium_minor: 1_200_000,
    employer_premium_minor: 5_800_000,
    max_dependants: 4,
  },
  {
    id: 'p3',
    name: 'Gold family',
    provider: 'Hygeia',
    currency: 'NGN',
    employee_premium_minor: 1_850_000,
    employer_premium_minor: 7_400_000,
    max_dependants: 4,
    recommended: true,
  },
];

const payslip = (id: string, period: string) => ({
  id,
  employee_id: 'u-tunde',
  employee_name: 'Tunde Bello',
  employee_number: 'CRY-0231',
  entity_name: 'Bloc MFB',
  period,
  pay_date: `${period}-25`,
  status: 'paid',
  currency: 'NGN',
  earnings: [
    { code: 'basic', label: 'Basic salary', amount_minor: 72_000_000 },
    { code: 'housing', label: 'Housing allowance', amount_minor: 24_000_000 },
    { code: 'transport', label: 'Transport allowance', amount_minor: 4_000_000 },
  ],
  deductions: [
    { code: 'paye', label: 'PAYE tax', amount_minor: 16_340_000 },
    { code: 'pension', label: 'Pension, employee 8%', amount_minor: 7_680_000 },
    { code: 'loan', label: 'Loan repayment', amount_minor: 2_780_000 },
  ],
  employer_contributions: [{ code: 'pension_er', label: 'Pension', amount_minor: 9_600_000 }],
  gross_minor: 100_000_000,
  net_minor: 73_200_000,
  total_deductions_minor: 26_800_000,
  bank_account: '****4417',
  bank_name: 'GTBank',
});

const LESSONS = [
  {
    id: 'ls1',
    title: 'Why compliance matters',
    type: 'document',
    duration_minutes: 5,
    body: 'Read the overview of your obligations.',
  },
  { id: 'ls2', title: 'Spotting red flags', type: 'video', duration_minutes: 12 },
];
const QUIZ = {
  id: 'qz1',
  title: 'Check your knowledge',
  pass_mark: 70,
  questions: [
    {
      id: 'qq1',
      prompt: 'Who must complete this course?',
      options: [
        { id: 'o1', label: 'Everyone' },
        { id: 'o2', label: 'Nobody' },
      ],
    },
  ],
};
const courseBase = [
  {
    id: 'c1',
    title: 'Data protection essentials',
    summary: 'Nigeria Data Protection Act, 25 min',
    category: 'Compliance',
    duration_minutes: 25,
    mandatory: true,
    due_date: inDays(17),
    lessons_count: 2,
  },
  {
    id: 'c2',
    title: 'Information security awareness',
    summary: 'Phishing, passwords, devices',
    category: 'Security',
    duration_minutes: 30,
    mandatory: true,
    lessons_count: 2,
  },
  {
    id: 'c3',
    title: 'Payments fundamentals',
    summary: 'Matches your role',
    category: 'Product',
    duration_minutes: 40,
    mandatory: false,
    lessons_count: 2,
  },
];
const courseDetail = (id: string) => {
  const base = courseBase.find((c) => c.id === id);
  if (!base) return null;
  const lessons = LESSONS.map((l) => ({
    ...l,
    id: `${id}-${l.id}`,
    complete: S.doneLessons.has(`${id}-${l.id}`),
  }));
  const done = lessons.filter((l) => l.complete).length;
  const passed = S.passed.has(id);
  return {
    ...base,
    enrolled: S.enrolled.has(id),
    progress: passed ? 100 : Math.round((done / lessons.length) * 80),
    lessons,
    quiz: { ...QUIZ, id: `${id}-qz` },
    certificate_id: passed ? `cert-${id}` : null,
    passed,
  };
};

/* ------------------------------------------------------------- handlers */
export const selfServiceHandlers: HttpHandler[] = [
  /* time off */
  http.get(`${API}/me/leave/balances`, () =>
    HttpResponse.json({
      data: [
        {
          type: 'annual',
          name: 'Annual leave',
          allowed: 20,
          taken: 6,
          pending: S.leave.filter((l) => l.status === 'pending').reduce((s, l) => s + l.days, 0),
          carry_over: 3,
          carry_over_expires: `${new Date().getUTCFullYear() + 1}-03-31`,
        },
        { type: 'sick', name: 'Sick leave', allowed: 10, taken: 1, pending: 0 },
      ],
    }),
  ),
  http.get(`${API}/me/leave/requests`, () =>
    HttpResponse.json({ data: S.leave, page: { total: S.leave.length } }),
  ),
  http.post(`${API}/me/leave/requests`, async ({ request }) => {
    const b = (await request.json()) as {
      type: string;
      start: string;
      end: string;
      reason?: string;
      half_day?: string;
    };
    if (!b.start || !b.end || b.end < b.start)
      return err(422, 'validation_failed', 'Check the dates.', {
        fields: { end: 'End date is before the start date' },
      });
    const days = b.half_day ? 0.5 : workdays(b.start, b.end);
    if (days > 20)
      return err(422, 'validation_failed', 'You do not have enough annual leave for these dates.', {
        fields: { end: 'Not enough balance' },
      });
    const l: Leave = {
      id: uid(),
      type: b.type,
      type_name: b.type === 'sick' ? 'Sick leave' : 'Annual leave',
      start: b.start,
      end: b.end,
      days,
      half_day: b.half_day,
      reason: b.reason ?? '',
      status: 'pending',
      approver_name: 'Olusayo Adeyemi',
      employee_name: 'Tunde Bello',
    };
    S.leave.unshift(l);
    return HttpResponse.json({ data: l }, { status: 201 });
  }),
  http.post(`${API}/me/leave/requests/:id/attachments`, () =>
    HttpResponse.json({ data: { ok: true } }, { status: 201 }),
  ),
  http.post(`${API}/me/leave/requests/:id/cancel`, ({ params }) => {
    const l = S.leave.find((x) => x.id === params.id);
    if (!l) return err(404, 'not_found', 'Request not found');
    l.status = 'cancelled';
    return HttpResponse.json({ data: l });
  }),
  http.get(`${API}/holidays`, () => HttpResponse.json({ data: HOLIDAYS })),
  http.get(`${API}/calendar/team`, () =>
    HttpResponse.json({
      data: [
        {
          id: 'c1',
          employee_name: 'Ngozi Eze',
          type: 'annual',
          start: inDays(2),
          end: inDays(3),
          status: 'approved',
        },
      ],
    }),
  ),
  http.get(`${API}/team/leave/requests`, ({ request }) =>
    isManager(request)
      ? HttpResponse.json({ data: S.team.filter((l) => l.status === 'pending') })
      : err(403, 'forbidden', 'Managers only'),
  ),
  http.post(`${API}/team/leave/requests/:id/:action`, ({ params }) => {
    const l = S.team.find((x) => x.id === params.id);
    if (l) l.status = params.action === 'approve' ? 'approved' : 'rejected';
    return HttpResponse.json({ data: l });
  }),

  /* payslips */
  http.get(`${API}/me/payslips`, () => {
    const mk = (back: number) => {
      const d = new Date();
      d.setUTCMonth(d.getUTCMonth() - back, 1);
      return d.toISOString().slice(0, 7);
    };
    const next = new Date();
    next.setUTCMonth(next.getUTCMonth() + 1, 1);
    return HttpResponse.json({
      data: [
        {
          id: 'ps-next',
          employee_id: 'u-tunde',
          period: next.toISOString().slice(0, 7),
          pay_date: inDays(20),
          status: 'locked',
          locked: true,
          currency: 'NGN',
        },
        ...[1, 2, 3].map((b) => ({
          id: `ps-${b}`,
          employee_id: 'u-tunde',
          period: mk(b),
          pay_date: `${mk(b)}-25`,
          status: 'paid',
          currency: 'NGN',
          net_minor: 73_200_000,
          gross_minor: 100_000_000,
        })),
      ],
      page: { total: 4 },
    });
  }),
  http.get(`${API}/me/payslips/:id`, ({ params }) => {
    const id = String(params.id);
    if (id === 'ps-next') return err(403, 'forbidden', 'This payslip opens on pay day');
    const back = Number(id.replace('ps-', '')) || 1;
    const d = new Date();
    d.setUTCMonth(d.getUTCMonth() - back, 1);
    return HttpResponse.json({ data: payslip(id, d.toISOString().slice(0, 7)) });
  }),
  http.get(
    `${API}/me/payslips/:id/pdf`,
    () => new HttpResponse('%PDF-1.4\n%%EOF', { headers: { 'Content-Type': 'application/pdf' } }),
  ),
  http.get(`${API}/me/pay-summary`, () =>
    HttpResponse.json({
      data: {
        year: new Date().getUTCFullYear(),
        currency: 'NGN',
        ytd: {
          gross_minor: 1_240_000_000,
          tax_minor: 178_000_000,
          pension_minor: 194_000_000,
          net_minor: 868_000_000,
        },
      },
    }),
  ),

  /* benefits */
  http.get(`${API}/me/benefits`, () =>
    HttpResponse.json({
      data: {
        plans: PLANS,
        enrolment: S.enrolment,
        open_enrolment: {
          open: true,
          closes_at: inDays(12),
          effective_date: `${new Date().getUTCFullYear() + 1}-01-01`,
        },
        other_benefits: [{ name: 'Group life cover', description: '3 times annual basic', status: 'Active' }],
      },
    }),
  ),
  http.get(`${API}/me/dependants`, () => HttpResponse.json({ data: S.deps })),
  http.post(`${API}/me/dependants`, async ({ request }) => {
    const b = (await request.json()) as Omit<Dep, 'id' | 'document_status'>;
    if (!b.name) return err(422, 'validation_failed', 'Name is required', { fields: { name: 'Required' } });
    const d: Dep = { id: uid(), document_status: 'document needed', ...b };
    S.deps.push(d);
    return HttpResponse.json({ data: d }, { status: 201 });
  }),
  http.delete(`${API}/me/dependants/:id`, ({ params }) => {
    S.deps = S.deps.filter((d) => d.id !== params.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/me/benefits/enrol`, async ({ request }) => {
    const b = (await request.json()) as { plan_id: string; dependant_ids: string[] };
    const plan = PLANS.find((p) => p.id === b.plan_id);
    if (!plan) return err(404, 'not_found', 'Plan not found');
    S.enrolment = {
      plan_id: plan.id,
      plan_name: plan.name,
      status: 'pending',
      effective_date: `${new Date().getUTCFullYear() + 1}-01-01`,
      dependant_ids: b.dependant_ids,
    };
    return HttpResponse.json({ data: S.enrolment }, { status: 201 });
  }),

  /* expenses */
  http.get(`${API}/expense-policy`, () =>
    HttpResponse.json({
      data: {
        currency: 'NGN',
        submit_within_days: 30,
        receipt_required_over_minor: 500_000,
        categories: [
          { code: 'travel', name: 'Travel and lodging', limit_minor: 9_000_000 },
          { code: 'meals', name: 'Meals and entertainment', limit_minor: 1_500_000 },
          { code: 'software', name: 'Software and subscriptions' },
        ],
      },
    }),
  ),
  http.get(`${API}/me/expenses`, () =>
    HttpResponse.json({ data: S.expenses, page: { total: S.expenses.length } }),
  ),
  http.get(`${API}/me/expenses/:id`, ({ params }) => {
    const e = S.expenses.find((x) => x.id === params.id);
    return e ? HttpResponse.json({ data: e }) : err(404, 'not_found', 'Claim not found');
  }),
  http.post(`${API}/me/expenses`, async ({ request }) => {
    const b = (await request.json()) as Partial<Exp>;
    const cat = b.category ?? 'other';
    const limit = cat === 'meals' ? 1_500_000 : cat === 'travel' ? 9_000_000 : Infinity;
    const e: Exp = {
      id: uid(),
      category: cat,
      category_name: cat,
      amount_minor: b.amount_minor ?? 0,
      currency: b.currency ?? 'NGN',
      date: b.date ?? ymd(new Date()),
      description: b.description ?? '',
      merchant: b.merchant,
      status: 'draft',
      flags: (b.amount_minor ?? 0) > limit ? ['over_limit'] : [],
      receipt_count: 0,
      employee_name: 'Tunde Bello',
      history: [],
    };
    S.expenses.unshift(e);
    return HttpResponse.json({ data: { id: e.id, flags: e.flags } }, { status: 201 });
  }),
  http.post(`${API}/me/expenses/:id/receipts`, ({ params }) => {
    const e = S.expenses.find((x) => x.id === params.id);
    if (e) e.receipt_count += 1;
    return HttpResponse.json({ data: { ok: true } }, { status: 201 });
  }),
  http.post(`${API}/me/expenses/:id/:action`, ({ params }) => {
    const e = S.expenses.find((x) => x.id === params.id);
    if (!e) return err(404, 'not_found', 'Claim not found');
    e.status = params.action === 'submit' ? 'submitted' : 'withdrawn';
    e.history.push({ action: e.status, at: new Date().toISOString(), by: 'Tunde Bello' });
    return HttpResponse.json({ data: e });
  }),
  http.get(`${API}/team/expenses`, ({ request }) =>
    isManager(request)
      ? HttpResponse.json({ data: S.teamExpenses.filter((e) => e.status === 'submitted') })
      : err(403, 'forbidden', 'Managers only'),
  ),
  http.post(`${API}/team/expenses/:id/:action`, ({ params }) => {
    const e = S.teamExpenses.find((x) => x.id === params.id);
    if (e) e.status = params.action === 'approve' ? 'approved' : 'rejected';
    return HttpResponse.json({ data: e });
  }),

  /* devices */
  http.get(`${API}/me/devices`, () => HttpResponse.json({ data: S.devices })),
  http.post(`${API}/me/devices/:id/acknowledge`, ({ params }) => {
    const d = S.devices.find((x) => x.id === params.id);
    if (d) d.acknowledged = true;
    return HttpResponse.json({ data: d });
  }),
  http.post(`${API}/me/devices/:id/report-issue`, async ({ request }) => {
    const b = (await request.json()) as { description?: string };
    if (!b.description)
      return err(422, 'validation_failed', 'Describe the problem', { fields: { description: 'Required' } });
    return HttpResponse.json({ data: { ok: true } }, { status: 201 });
  }),

  /* performance */
  http.get(`${API}/me/performance`, () =>
    HttpResponse.json({
      data: {
        cycle: { id: 'cy1', name: 'H2 review cycle', status: 'open', self_review_due: inDays(9) },
        goals: S.goals,
        review: { id: 'rv1', status: 'open', self_review_due: inDays(9) },
      },
    }),
  ),
  http.post(`${API}/me/goals`, async ({ request }) => {
    const b = (await request.json()) as Record<string, unknown>;
    const g = { id: uid(), progress: 0, status: 'on_track', ...b };
    S.goals.push(g);
    return HttpResponse.json({ data: g }, { status: 201 });
  }),
  http.patch(`${API}/me/goals/:id`, async ({ params, request }) => {
    const g = S.goals.find((x) => x.id === params.id);
    if (g) Object.assign(g, await request.json());
    return HttpResponse.json({ data: g });
  }),
  http.get(`${API}/me/feedback`, () => HttpResponse.json({ data: { received: S.feedback, given: [] } })),
  http.post(`${API}/me/feedback`, async ({ request }) => {
    const b = (await request.json()) as { message?: string };
    return HttpResponse.json({ data: { id: uid(), message: b.message } }, { status: 201 });
  }),
  http.post(`${API}/me/reviews/:id/self`, () => HttpResponse.json({ data: { ok: true } }, { status: 201 })),
  http.get(`${API}/team/reviews`, ({ request }) =>
    isManager(request)
      ? HttpResponse.json({
          data: [
            {
              id: 'tr1',
              employee_name: 'Ngozi Eze',
              status: 'awaiting_manager',
              self_summary: 'Delivered the reconciliation rebuild.',
            },
          ],
        })
      : err(403, 'forbidden', 'Managers only'),
  ),
  http.post(`${API}/team/reviews/:id/manager`, () =>
    HttpResponse.json({ data: { ok: true } }, { status: 201 }),
  ),

  /* surveys */
  http.get(`${API}/me/surveys`, () =>
    HttpResponse.json({
      data: [
        {
          id: 's1',
          title: 'Pulse survey: December',
          description: '5 quick questions',
          anonymous: true,
          responded: S.surveyDone.has('s1'),
          question_count: 3,
          closes_at: inDays(7),
        },
        { id: 's0', title: 'Q3 engagement', anonymous: true, responded: true, question_count: 12 },
      ],
    }),
  ),
  http.get(`${API}/surveys/:id`, ({ params }) =>
    HttpResponse.json({
      data: {
        id: params.id,
        title: 'Pulse survey: December',
        anonymous: true,
        responded: S.surveyDone.has(String(params.id)),
        min_cohort: 5,
        questions: [
          {
            id: 'q1',
            type: 'scale',
            prompt: 'I have the tools and information I need to do my job well.',
            scale_min: 1,
            scale_max: 5,
          },
          {
            id: 'q2',
            type: 'scale',
            prompt: 'I would recommend Cray as a place to work.',
            scale_min: 0,
            scale_max: 10,
          },
          { id: 'q3', type: 'text', prompt: 'Anything to add?', required: false },
        ],
      },
    }),
  ),
  http.post(`${API}/surveys/:id/respond`, ({ params }) => {
    if (S.surveyDone.has(String(params.id))) return err(409, 'conflict', 'You have already responded');
    S.surveyDone.add(String(params.id));
    return HttpResponse.json({ data: { ok: true } }, { status: 201 });
  }),

  /* learning */
  http.get(`${API}/learning/catalogue`, () =>
    HttpResponse.json({
      data: courseBase.map((c) => ({
        ...c,
        enrolled: S.enrolled.has(c.id),
        progress: S.passed.has(c.id) ? 100 : 0,
      })),
    }),
  ),
  http.get(`${API}/me/learning`, () =>
    HttpResponse.json({
      data: {
        assigned: courseBase
          .filter((c) => c.mandatory)
          .map((c) => ({
            ...c,
            enrolled: S.enrolled.has(c.id),
            progress: S.passed.has(c.id) ? 100 : 0,
            status: S.passed.has(c.id) ? 'completed' : 'not_started',
          })),
        in_progress: [{ ...courseBase[1], enrolled: true, progress: 40, status: 'in_progress' }],
        completed: [],
        certificates: [...S.passed].map((id) => ({
          id: `cert-${id}`,
          course_id: id,
          course_title: courseBase.find((c) => c.id === id)?.title,
          issued_at: ago(1),
        })),
        stats: { hours: 14.5, group_average_hours: 11 },
      },
    }),
  ),
  http.get(`${API}/learning/courses/:id`, ({ params }) => {
    const c = courseDetail(String(params.id));
    return c ? HttpResponse.json({ data: c }) : err(404, 'not_found', 'Course not found');
  }),
  http.post(`${API}/learning/courses/:id/enrol`, ({ params }) => {
    S.enrolled.add(String(params.id));
    return HttpResponse.json({ data: { ok: true } }, { status: 201 });
  }),
  http.post(`${API}/learning/lessons/:id/progress`, ({ params }) => {
    S.doneLessons.add(String(params.id));
    return HttpResponse.json({ data: { ok: true } });
  }),
  http.post(`${API}/learning/quizzes/:id/attempt`, async ({ params, request }) => {
    const b = (await request.json()) as { answers: { option_ids: string[] }[] };
    const passed = b.answers.some((a) => a.option_ids.includes('o1'));
    const courseId = String(params.id).replace('-qz', '');
    if (passed) S.passed.add(courseId);
    return HttpResponse.json({
      data: {
        score: passed ? 100 : 0,
        passed,
        pass_mark: 70,
        certificate_id: passed ? `cert-${courseId}` : null,
      },
    });
  }),
  http.get(
    `${API}/me/certificates/:id`,
    () => new HttpResponse('%PDF-1.4\n%%EOF', { headers: { 'Content-Type': 'application/pdf' } }),
  ),
];
