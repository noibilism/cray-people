import { http, HttpResponse, type HttpHandler } from 'msw';
import { mockDepartmentLabel } from './departments';

const API = '*/api/v1';
const err = (status: number, code: string, message: string, details: Record<string, unknown> = {}) =>
  HttpResponse.json({ error: { code, message, details, request_id: 'req_mock_recruit' } }, { status });

type R = Record<string, unknown>;

/** The last body the mock received on a vacancy write (tests assert that `department_id` is sent). */
export let lastVacancyBody: Record<string, unknown> | null = null;

/** Stateful recruitment + public careers mock. */
export function createRecruitmentHandlers(): HttpHandler[] {
  const vacancies: R[] = [
    {
      id: 'v1',
      title: 'Backend engineer',
      department: 'Platform',
      department_id: 'd-plt',
      department_path: 'Engineering / Platform',
      location: 'Lagos',
      entity_name: 'GPay Instant Solutions',
      employment_type: 'full_time',
      work_mode: 'hybrid',
      description: 'Build payment rails.',
      requirements: 'Go or Node',
      status: 'published',
      applicants_count: 3,
      posted_at: '2026-11-12T08:00:00Z',
    },
    {
      id: 'v2',
      title: 'Compliance analyst',
      department: 'Compliance',
      location: 'Lagos',
      entity_name: 'Bloc MFB',
      employment_type: 'full_time',
      work_mode: 'on_site',
      description: 'AML monitoring.',
      status: 'draft',
      applicants_count: 0,
    },
  ];
  const apps: R[] = [
    {
      id: 'a1',
      vacancy_id: 'v1',
      vacancy_title: 'Backend engineer',
      first_name: 'Tola',
      last_name: 'Ajayi',
      email: 'tola@example.test',
      phone: '+2348011111111',
      stage: 'applied',
      applied_at: new Date().toISOString(),
      scorecard_due: true,
      notes: [],
      scorecards: [],
      interviews: [],
      offer: null,
    },
    {
      id: 'a2',
      vacancy_id: 'v1',
      vacancy_title: 'Backend engineer',
      first_name: 'Fatima',
      last_name: 'Bello',
      email: 'fatima@example.test',
      stage: 'interview',
      applied_at: new Date().toISOString(),
      notes: [],
      scorecards: [],
      interviews: [],
      offer: null,
    },
    {
      id: 'a3',
      vacancy_id: 'v1',
      vacancy_title: 'Backend engineer',
      first_name: 'Ngozi',
      last_name: 'Ibe',
      email: 'ngozi@example.test',
      stage: 'offer',
      applied_at: new Date().toISOString(),
      notes: [],
      scorecards: [],
      interviews: [],
      offer: null,
    },
  ];
  const find = (id: unknown) => apps.find((a) => a.id === id);
  const list = (a: R) => {
    const { notes: _n, scorecards: _s, interviews: _i, offer: _o, ...rest } = a;
    void _n;
    void _s;
    void _i;
    void _o;
    return rest;
  };
  return [
    http.get(`${API}/admin/recruitment/vacancies`, () =>
      HttpResponse.json({ data: vacancies, page: { total: vacancies.length } }),
    ),
    http.post(`${API}/admin/recruitment/vacancies`, async ({ request }) => {
      const b = (await request.json()) as R;
      if (!b.title)
        return err(422, 'validation_failed', 'Invalid', { fields: { title: 'Title is required' } });
      const dept = mockDepartmentLabel(b.department_id);
      if (b.department_id && !dept)
        return err(422, 'validation_failed', 'Invalid', { fields: { department_id: 'is not a department' } });
      lastVacancyBody = b;
      const v = { id: `v${vacancies.length + 1}`, status: 'draft', applicants_count: 0, ...b, ...(dept ?? {}) };
      vacancies.push(v);
      return HttpResponse.json({ data: v }, { status: 201 });
    }),
    http.patch(`${API}/admin/recruitment/vacancies/:id`, async ({ params, request }) => {
      const v = vacancies.find((x) => x.id === params.id);
      if (!v) return err(404, 'not_found', 'Not found');
      const b = (await request.json()) as R;
      lastVacancyBody = b;
      Object.assign(v, b, mockDepartmentLabel(b.department_id) ?? {});
      return HttpResponse.json({ data: v });
    }),
    http.post(`${API}/admin/recruitment/vacancies/:id/publish`, ({ params }) => {
      const v = vacancies.find((x) => x.id === params.id);
      if (!v) return err(404, 'not_found', 'Not found');
      Object.assign(v, { status: 'published', posted_at: new Date().toISOString() });
      return HttpResponse.json({ data: v });
    }),
    http.post(`${API}/admin/recruitment/vacancies/:id/close`, ({ params }) => {
      const v = vacancies.find((x) => x.id === params.id);
      if (!v) return err(404, 'not_found', 'Not found');
      v.status = 'closed';
      return HttpResponse.json({ data: v });
    }),
    http.get(`${API}/admin/recruitment/applications`, ({ request }) => {
      const vac = new URL(request.url).searchParams.get('vacancy');
      const data = apps.filter((a) => !vac || a.vacancy_id === vac).map(list);
      return HttpResponse.json({ data, page: { total: data.length } });
    }),
    http.get(`${API}/admin/recruitment/applications/:id`, ({ params }) => {
      const a = find(params.id);
      return a ? HttpResponse.json({ data: a }) : err(404, 'not_found', 'Not found');
    }),
    http.post(`${API}/admin/recruitment/applications/:id/move`, async ({ params, request }) => {
      const a = find(params.id);
      const b = (await request.json()) as { stage?: string };
      if (!a) return err(404, 'not_found', 'Not found');
      if (b.stage === 'applied' && a.stage === 'offer')
        return err(409, 'conflict', 'Cannot move back from an offer');
      a.stage = b.stage;
      return HttpResponse.json({ data: a });
    }),
    http.post(`${API}/admin/recruitment/applications/:id/notes`, async ({ params, request }) => {
      const a = find(params.id);
      if (!a) return err(404, 'not_found', 'Not found');
      const b = (await request.json()) as R;
      (a.notes as R[]).push({
        id: `n${(a.notes as R[]).length + 1}`,
        author_name: 'Amina Okafor',
        created_at: new Date().toISOString(),
        ...b,
      });
      return HttpResponse.json({ data: a }, { status: 201 });
    }),
    http.post(`${API}/admin/recruitment/applications/:id/scorecards`, async ({ params, request }) => {
      const a = find(params.id);
      if (!a) return err(404, 'not_found', 'Not found');
      (a.scorecards as R[]).push({ author_name: 'Amina Okafor', ...((await request.json()) as R) });
      return HttpResponse.json({ data: a }, { status: 201 });
    }),
    http.post(`${API}/admin/recruitment/applications/:id/interviews`, async ({ params, request }) => {
      const a = find(params.id);
      if (!a) return err(404, 'not_found', 'Not found');
      (a.interviews as R[]).push((await request.json()) as R);
      return HttpResponse.json({ data: a }, { status: 201 });
    }),
    http.post(`${API}/admin/recruitment/applications/:id/offer`, async ({ params, request }) => {
      const a = find(params.id);
      if (!a) return err(404, 'not_found', 'Not found');
      a.offer = { status: 'sent', ...((await request.json()) as R) };
      return HttpResponse.json({ data: a }, { status: 201 });
    }),
    http.post(`${API}/admin/recruitment/applications/:id/hire`, async ({ params, request }) => {
      const a = find(params.id);
      const b = (await request.json()) as { start_date?: string; entity?: string };
      if (!a) return err(404, 'not_found', 'Not found');
      if (!b.start_date)
        return err(422, 'validation_failed', 'Invalid', { fields: { start_date: 'Start date is required' } });
      a.stage = 'hired';
      return HttpResponse.json({ data: { employee_id: 'emp-new' } }, { status: 201 });
    }),
    http.get(`${API}/admin/recruitment/funnel`, () =>
      HttpResponse.json({
        data: {
          stages: [
            { stage: 'applied', count: 24 },
            { stage: 'screening', count: 11 },
            { stage: 'interview', count: 6 },
            { stage: 'offer', count: 2 },
            { stage: 'hired', count: 1 },
          ],
          time_to_hire_days: 31,
          target_days: 35,
          offer_acceptance_pct: 82,
          active_candidates: 44,
          offers_out: 2,
          slowest_stage: 'Interview scheduling',
        },
      }),
    ),
    http.get(`${API}/admin/recruitment/compare`, ({ request }) => {
      const ids = (new URL(request.url).searchParams.get('ids') ?? '').split(',');
      const data = ids.map((id, i) => ({
        id,
        name: `Candidate ${id}`,
        stage: 'interview',
        score: 3 + i * 0.5,
        recommendation: 'yes',
        ratings: [{ criterion: 'Technical skill', score: 4 }],
      }));
      return HttpResponse.json({ data });
    }),
    // public careers
    http.get(`${API}/public/:slug/vacancies`, ({ params }) => {
      if (params.slug === 'no-such-tenant') return err(404, 'not_found', 'Unknown organisation');
      return HttpResponse.json({
        data: vacancies.filter((v) => ['published', 'open'].includes(String(v.status))),
        page: { total: 1 },
      });
    }),
    http.get(`${API}/public/:slug/vacancies/:id`, ({ params }) => {
      const v = vacancies.find((x) => x.id === params.id && ['published', 'open'].includes(String(x.status)));
      return v ? HttpResponse.json({ data: v }) : err(404, 'not_found', 'Role not found');
    }),
    http.post(`${API}/public/:slug/vacancies/:id/apply`, async ({ request }) => {
      const fd = await request.formData();
      if (!fd.get('email'))
        return err(422, 'validation_failed', 'Invalid', { fields: { email: 'Email is required' } });
      return HttpResponse.json({ data: { id: 'app-new' } }, { status: 201 });
    }),
  ];
}

export const recruitmentHandlers = createRecruitmentHandlers();
