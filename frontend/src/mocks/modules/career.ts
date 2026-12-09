import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

/* ---------- ladders ---------- */
interface Family {
  id: string;
  name: string;
  code: string;
  description: string;
  active: boolean;
  sort: number;
}
interface Level {
  id: string;
  title: string;
  rank: number;
  active: boolean;
}
interface GradeBand {
  grade_id: string;
  grade_name: string;
  levels: Level[];
}
interface Comp {
  id: string;
  family_id: string;
  grade_id: string;
  entity_id: string | null;
  title: string;
  description: string;
  example_behaviour: string;
  sort: number;
}

const seedFamilies = (): Family[] => [
  { id: 'fam-eng', name: 'Engineering', code: 'ENG', description: 'Builds and runs our products.', active: true, sort: 1 },
  { id: 'fam-ops', name: 'Operations', code: 'OPS', description: 'Keeps payments moving.', active: true, sort: 2 },
];
const seedGrades = (): GradeBand[] => [
  {
    grade_id: 'g3',
    grade_name: 'G3',
    levels: [
      { id: 'lv-e1', title: 'Engineer I', rank: 1, active: true },
      { id: 'lv-e2', title: 'Engineer II', rank: 2, active: true },
    ],
  },
  { grade_id: 'g4', grade_name: 'G4', levels: [{ id: 'lv-se', title: 'Senior Engineer', rank: 3, active: true }] },
  { grade_id: 'g5', grade_name: 'G5', levels: [] },
];
const seedComps = (): Comp[] => [
  {
    id: 'cp-1',
    family_id: 'fam-eng',
    grade_id: 'g4',
    entity_id: null,
    title: 'Owns delivery',
    description: 'Takes a feature from idea to production.',
    example_behaviour: 'Breaks a project into weekly steps and tells the team early when one slips.',
    sort: 1,
  },
  {
    id: 'cp-2',
    family_id: 'fam-eng',
    grade_id: 'g4',
    entity_id: null,
    title: 'Mentors others',
    description: 'Helps newer engineers grow.',
    example_behaviour: 'Reviews pull requests with clear, kind feedback.',
    sort: 2,
  },
];
let families = seedFamilies();
let grades = seedGrades();
let comps = seedComps();
let notes: Record<string, string> = { 'fam-eng:lv-se': 'Leads a small project without daily direction.' };

/* ---------- people ---------- */
interface PersonRow {
  employee_id: string;
  name: string;
  entity_name: string;
  grade: { id: string; name: string } | null;
  family: { id: string; name: string } | null;
  level: { id: string; title: string; rank: number } | null;
  level_grade?: { id: string; name: string } | null;
  grade_differs?: boolean;
  plan_status: string | null;
  plan_overdue?: boolean;
  plan_due?: string | null;
}
const G = (n: string) => ({ id: n.toLowerCase(), name: n });
const seedPeople = (): PersonRow[] => [
  { employee_id: 'p-1', name: 'Amara Okafor', entity_name: 'Cray Nigeria', grade: G('G3'), family: { id: 'fam-eng', name: 'Engineering' }, level: { id: 'lv-e2', title: 'Engineer II', rank: 2 }, plan_status: 'active', plan_overdue: false, plan_due: '2026-12-31' },
  { employee_id: 'p-2', name: 'Daniel Asante', entity_name: 'Cray Nigeria', grade: G('G4'), family: null, level: null, plan_status: null, plan_overdue: true, plan_due: '2026-12-31' },
  { employee_id: 'p-3', name: 'Tunde Bello', entity_name: 'Cray Ghana', grade: G('G3'), family: null, level: null, plan_status: null },
];
let people = seedPeople();

/* ---------- plans ---------- */
interface MockComment {
  id: string;
  author_name: string;
  body: string;
  created_at: string;
}
interface MockGoal {
  id: string;
  title: string;
  description: string;
  target_date: string | null;
  status: string;
  course: { id: string; title: string; progress_pct: number } | null;
  perf_goal: { id: string; title: string } | null;
  proposed_by: 'employee' | 'manager';
  agreed: boolean;
  comments: MockComment[];
}
interface MockPlan {
  id: string;
  status: string;
  goals: MockGoal[];
}
const COURSES: Record<string, { title: string; progress_pct: number }> = {
  c1: { title: 'Data protection essentials', progress_pct: 60 },
  c2: { title: 'Information security awareness', progress_pct: 0 },
  c3: { title: 'Payments fundamentals', progress_pct: 100 },
};
const PERF: Record<string, string> = { g1: 'Ship the payouts API', g2: 'Cut incident response time' };

const ladderOf = () =>
  grades
    .flatMap((g) => g.levels.map((l) => ({ id: l.id, title: l.title, grade: g.grade_name, rank: l.rank })))
    .sort((a, b) => a.rank - b.rank);

const compView = (gradeId: string) =>
  comps
    .filter((c) => c.family_id === 'fam-eng' && c.grade_id === gradeId)
    .map((c) => ({ id: c.id, title: c.title, description: c.description, example_behaviour: c.example_behaviour }));

const seedPlans = (): Record<string, MockPlan | null> => ({
  me: {
    id: 'plan-me',
    status: 'active',
    goals: [
      {
        id: 'gl-1',
        title: 'Lead a small project',
        description: 'Own the settlement report rebuild.',
        target_date: '2027-03-31',
        status: 'in_progress',
        course: { id: 'c1', ...COURSES.c1! },
        perf_goal: { id: 'g1', title: PERF.g1! },
        proposed_by: 'manager',
        agreed: true,
        comments: [{ id: 'cm-1', author_name: 'Tunde Bello', body: 'Good scope. Let us review in January.', created_at: '2026-12-01T09:00:00Z' } ],
      },
      {
        id: 'gl-2',
        title: 'Learn payments basics',
        description: '',
        target_date: null,
        status: 'not_started',
        course: null,
        perf_goal: null,
        proposed_by: 'employee',
        agreed: false,
        comments: [],
      },
    ],
  },
  'e-10': { id: 'plan-10', status: 'active', goals: [] },
  'e-11': null,
});
let plans = seedPlans();
let meMapped = true;

/* ---------- quarterly check-ins and plan due date ---------- */
interface MockSide {
  confirmed: boolean;
  confirmed_at: string | null;
  by_name: string | null;
  note: string | null;
}
interface MockCheckin {
  id: string | null;
  period: string;
  period_start: string;
  period_end: string;
  status: 'open' | 'waiting_for_employee' | 'waiting_for_manager' | 'confirmed';
  employee: MockSide;
  manager: MockSide;
  hr: MockSide;
}
const noSide = (): MockSide => ({ confirmed: false, confirmed_at: null, by_name: null, note: null });
const seedCheckins = (): Record<string, MockCheckin[]> => {
  const rows = (): MockCheckin[] => [
    { id: null, period: '2026-Q4', period_start: '2026-10-01', period_end: '2026-12-31', status: 'open', employee: noSide(), manager: noSide(), hr: noSide() },
    {
      id: 'ck-q3',
      period: '2026-Q3',
      period_start: '2026-07-01',
      period_end: '2026-09-30',
      status: 'confirmed',
      employee: { confirmed: true, confirmed_at: '2026-09-20T09:00:00Z', by_name: 'Amara Okafor', note: 'Reviewed the goals.' },
      manager: { confirmed: true, confirmed_at: '2026-09-21T09:00:00Z', by_name: 'Tunde Bello', note: null },
      hr: noSide(),
    },
  ];
  return { me: rows(), 'e-10': rows(), 'e-11': rows() };
};
let checkins = seedCheckins();
let settings: { plan_due_date: string | null; updated_by_name?: string; updated_at?: string } = { plan_due_date: null };
let meDue: { plan_due: string | null; plan_overdue: boolean } = { plan_due: null, plan_overdue: false };
/** Test helper: set the due date and overdue flag the employee sees on /me/career. */
export const setMyPlanDue = (plan_due: string | null, plan_overdue = false) => {
  meDue = { plan_due, plan_overdue };
};
/** Test helper: replace the check-in rows for `me`, a team member or a person. */
export const setCheckins = (key: string, rows: MockCheckin[]) => {
  checkins[key] = rows;
};
export const mockCheckin = (over: Partial<MockCheckin> = {}): MockCheckin => ({
  id: null,
  period: '2026-Q4',
  period_start: '2026-10-01',
  period_end: '2026-12-31',
  status: 'open',
  employee: noSide(),
  manager: noSide(),
  hr: noSide(),
  ...over,
});

function confirmCheckin(key: string, who: 'employee' | 'manager' | 'hr', period: string, note: unknown, by: string) {
  const row = checkins[key]?.find((c) => c.period === period);
  if (!row) return mockErr(404, 'not_found', 'Check-in not found');
  if (row[who].confirmed) return mockErr(409, 'conflict', 'You have already confirmed this quarter');
  if (typeof note === 'string' && note.length > 1000) return mockErr(422, 'validation_failed', 'Invalid', { fields: { note: 'must be at most 1000 characters' } });
  row.id ??= mockId('ck');
  row[who] = { confirmed: true, confirmed_at: '2026-12-09T09:00:00Z', by_name: by, note: typeof note === 'string' && note ? note : null };
  if (who !== 'hr') {
    const e = row.employee.confirmed;
    const m = row.manager.confirmed;
    row.status = e && m ? 'confirmed' : e ? 'waiting_for_manager' : 'waiting_for_employee';
  }
  return HttpResponse.json({ data: row });
}
export const setCareerMapped = (v: boolean) => {
  meMapped = v;
};

const team = [
  { employee_id: 'e-10', name: 'Ife Adeyemi', level: 'Engineer II', grade: 'G3', level_id: 'lv-e2', readiness: { state: 'building', reasons: ['1 of 2 goals done', 'One course in progress'] } },
  { employee_id: 'e-11', name: 'Kofi Mensah', level: 'Engineer I', grade: 'G3', level_id: 'lv-e1', readiness: { state: 'not_enough_data', reasons: ['No development plan yet'] } },
];

function careerFor(id: string, levelId: string, name?: string) {
  const ladder = ladderOf();
  const idx = ladder.findIndex((l) => l.id === levelId);
  const cur = ladder[idx];
  const next = idx >= 0 ? (ladder[idx + 1] ?? null) : null;
  const nextGrade = next ? grades.find((g) => g.levels.some((l) => l.id === next.id)) : undefined;
  const gradeOf = (n?: string) => (n ? { id: n.toLowerCase(), name: n, code: n } : null);
  return {
    ...(name ? { employee: { id, name } } : {}),
    family: { id: 'fam-eng', name: 'Engineering', code: 'ENG' },
    grade: gradeOf(cur?.grade),
    level: cur ? { id: cur.id, title: cur.title, rank: cur.rank, note: notes[`fam-eng:${cur.id}`] ?? '', grade: gradeOf(cur.grade) } : null,
    next_level: next ? { id: next.id, title: next.title, rank: next.rank, note: notes[`fam-eng:${next.id}`] ?? '', grade: gradeOf(next.grade) } : null,
    ladder: ladder.map((l) => ({ ...l, current: l.id === levelId })),
    competencies_current: cur ? compView(grades.find((g) => g.grade_name === cur.grade)?.grade_id ?? '') : [],
    competencies_next: nextGrade ? compView(nextGrade.grade_id) : [],
    plan: plans[id] ? { ...plans[id], goal_limit: 4, can_add_goal: plans[id]!.goals.length < 4 } : null,
  };
}

function addGoal(planKey: string, b: Record<string, unknown>, by: 'employee' | 'manager') {
  const plan = plans[planKey] ?? (plans[planKey] = { id: mockId('plan'), status: 'active', goals: [] });
  if (plan.goals.length >= 4) return mockErr(422, 'validation_failed', 'A plan can have up to 4 goals', { fields: { goals: 'A plan can have up to 4 goals' } });
  if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
  const cid = (b.course_id as string | null) ?? null;
  const pid = (b.perf_goal_id as string | null) ?? null;
  const g: MockGoal = {
    id: mockId('gl'),
    title: String(b.title),
    description: String(b.description ?? ''),
    target_date: (b.target_date as string | null) ?? null,
    status: String(b.status ?? 'not_started'),
    course: cid && COURSES[cid] ? { id: cid, ...COURSES[cid] } : null,
    perf_goal: pid && PERF[pid] ? { id: pid, title: PERF[pid] } : null,
    proposed_by: by,
    agreed: by === 'manager',
    comments: [],
  };
  plan.goals.push(g);
  return HttpResponse.json({ data: g }, { status: 201 });
}

function findGoal(id: string) {
  for (const [k, p] of Object.entries(plans)) {
    const g = p?.goals.find((x) => x.id === id);
    if (g && p) return { key: k, plan: p, goal: g };
  }
  return null;
}

export function resetCareerMock() {
  families = seedFamilies();
  grades = seedGrades();
  comps = seedComps();
  notes = { 'fam-eng:lv-se': 'Leads a small project without daily direction.' };
  people = seedPeople();
  plans = seedPlans();
  meMapped = true;
  checkins = seedCheckins();
  settings = { plan_due_date: null };
  meDue = { plan_due: null, plan_overdue: false };
}

export const careerHandlers = [
  /* admin: families */
  http.get(`${API}/admin/career/families`, () => mockPage(families)),
  http.post(`${API}/admin/career/families`, async ({ request }) => {
    const b = (await request.json()) as Partial<Family>;
    if (!b.name) return mockErr(422, 'validation_failed', 'Invalid', { fields: { name: 'is required' } });
    if (!b.code) return mockErr(422, 'validation_failed', 'Invalid', { fields: { code: 'is required' } });
    if (families.some((f) => f.code && f.code === b.code))
      return mockErr(422, 'validation_failed', 'Invalid', { fields: { code: 'is already used' } });
    const f: Family = { id: mockId('fam'), name: b.name, code: b.code ?? '', description: b.description ?? '', active: true, sort: families.length + 1 };
    families.push(f);
    return HttpResponse.json({ data: f }, { status: 201 });
  }),
  http.patch(`${API}/admin/career/families/:id`, async ({ params, request }) => {
    const f = families.find((x) => x.id === params.id);
    if (!f) return mockErr(404, 'not_found', 'Family not found');
    Object.assign(f, await request.json());
    return HttpResponse.json({ data: f });
  }),
  http.delete(`${API}/admin/career/families/:id`, ({ params }) => {
    families = families.filter((x) => x.id !== params.id);
    return new HttpResponse(null, { status: 204 });
  }),

  /* admin: levels */
  http.get(`${API}/admin/career/levels`, () => mockPage(grades)),
  http.get(`${API}/admin/career/level-notes`, ({ request }) => {
    const fam = new URL(request.url).searchParams.get('family_id');
    return mockPage(
      Object.entries(notes)
        .filter(([k]) => !fam || k.startsWith(`${fam}:`))
        .map(([k, note]) => ({ family_id: k.split(':')[0], level_id: k.split(':')[1], note })),
    );
  }),
  http.post(`${API}/admin/career/levels`, async ({ request }) => {
    const b = (await request.json()) as { grade_id?: string; title?: string; rank?: number };
    const g = grades.find((x) => x.grade_id === b.grade_id);
    if (!g) return mockErr(422, 'validation_failed', 'Invalid', { fields: { grade_id: 'is not a grade' } });
    if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
    const l: Level = { id: mockId('lv'), title: b.title, rank: b.rank ?? g.levels.length + 1, active: true };
    g.levels.push(l);
    return HttpResponse.json({ data: l }, { status: 201 });
  }),
  http.patch(`${API}/admin/career/levels/:id`, async ({ params, request }) => {
    const l = grades.flatMap((g) => g.levels).find((x) => x.id === params.id);
    if (!l) return mockErr(404, 'not_found', 'Level not found');
    Object.assign(l, await request.json());
    return HttpResponse.json({ data: l });
  }),

  /* admin: competencies and notes */
  http.get(`${API}/admin/career/competencies`, ({ request }) => {
    const u = new URL(request.url).searchParams;
    return mockPage(comps.filter((c) => c.family_id === u.get('family_id') && c.grade_id === u.get('grade_id')));
  }),
  http.post(`${API}/admin/career/competencies`, async ({ request }) => {
    const b = (await request.json()) as Partial<Comp>;
    if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
    const c: Comp = {
      id: mockId('cp'),
      family_id: b.family_id ?? '',
      grade_id: b.grade_id ?? '',
      entity_id: b.entity_id ?? null,
      title: b.title,
      description: b.description ?? '',
      example_behaviour: b.example_behaviour ?? '',
      sort: comps.length + 1,
    };
    comps.push(c);
    return HttpResponse.json({ data: c }, { status: 201 });
  }),
  http.patch(`${API}/admin/career/competencies/:id`, async ({ params, request }) => {
    const c = comps.find((x) => x.id === params.id);
    if (!c) return mockErr(404, 'not_found', 'Competency not found');
    Object.assign(c, await request.json());
    return HttpResponse.json({ data: c });
  }),
  http.delete(`${API}/admin/career/competencies/:id`, ({ params }) => {
    comps = comps.filter((x) => x.id !== params.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.put(`${API}/admin/career/level-notes`, async ({ request }) => {
    const b = (await request.json()) as { family_id: string; level_id: string; note: string };
    notes[`${b.family_id}:${b.level_id}`] = b.note;
    return HttpResponse.json({ data: b });
  }),

  /* admin: people, map, coverage, one person */
  http.get(`${API}/admin/career/people`, ({ request }) => {
    const u = new URL(request.url).searchParams;
    const q = (u.get('q') ?? '').toLowerCase();
    const rows = people.filter(
      (p) =>
        (!q || p.name.toLowerCase().includes(q)) &&
        (u.get('unmapped') !== 'true' || !p.family),
    );
    return mockPage(rows);
  }),
  http.post(`${API}/admin/career/map`, async ({ request }) => {
    const b = (await request.json()) as { employee_ids: string[]; family_id: string; level_id: string };
    const fam = families.find((f) => f.id === b.family_id);
    const band = grades.find((g) => g.levels.some((l) => l.id === b.level_id));
    const lvl = band?.levels.find((l) => l.id === b.level_id);
    if (!fam || !lvl) return mockErr(422, 'validation_failed', 'Invalid', { fields: { level_id: 'is not a level' } });
    const data = b.employee_ids.map((id) => {
      const p = people.find((x) => x.employee_id === id);
      if (!p) return { employee_id: id, result: 'not_found' };
      const mismatch = p.grade?.name !== band?.grade_name;
      Object.assign(p, { family: { id: fam.id, name: fam.name }, level: { id: lvl.id, title: lvl.title, rank: lvl.rank } });
      return {
        employee_id: id,
        name: p.name,
        result: 'mapped',
        ...(mismatch ? { warning: `Employee grade is ${p.grade?.name}, this level is in ${band?.grade_name}` } : {}),
      };
    });
    return HttpResponse.json({ data });
  }),
  http.get(`${API}/admin/career/coverage`, () =>
    mockPage([
      { entity_id: 'ent-ng', entity_name: 'Cray Nigeria', employees: 120, mapped: 80, with_active_plan: 40, goals_total: 90, goals_with_course: 50, goals_done: 20, courses_completed_from_plans: 12, with_plan_overdue: 7 },
      { entity_id: 'ent-gh', entity_name: 'Cray Ghana', employees: 30, mapped: 0, with_active_plan: 0, goals_total: 0, goals_with_course: 0, goals_done: 0, courses_completed_from_plans: 0, with_plan_overdue: 0 },
    ]),
  ),
  http.get(`${API}/admin/career/employees/:id`, ({ params }) => {
    const t = team.find((x) => x.employee_id === params.id);
    if (!t) return mockErr(404, 'not_found', 'Employee not found');
    return HttpResponse.json({ data: { ...careerFor(t.employee_id, t.level_id, t.name), readiness: t.readiness } });
  }),

  /* employee */
  http.get(`${API}/me/career`, () =>
    meMapped
      ? HttpResponse.json({ data: { ...careerFor('me', 'lv-e2'), ...meDue } })
      : HttpResponse.json({ data: { family: null, level: null, grade: null, next_level: null, competencies_current: [], competencies_next: [], plan: null } }),
  ),
  http.post(`${API}/me/career/plan`, async ({ request }) => {
    const b = (await request.json().catch(() => ({}))) as { status?: string };
    plans.me = { id: mockId('plan'), status: b.status === 'active' ? 'active' : 'draft', goals: [] };
    return HttpResponse.json({ data: plans.me }, { status: 201 });
  }),
  http.patch(`${API}/me/career/plan`, async ({ request }) => {
    const b = (await request.json().catch(() => ({}))) as { status?: string };
    if (!plans.me) return mockErr(404, 'not_found', 'Development plan not found');
    if (b.status === 'active' && plans.me.status === 'draft') plans.me.status = 'active';
    return HttpResponse.json({ data: plans.me });
  }),
  http.post(`${API}/me/career/plan/goals`, async ({ request }) => addGoal('me', (await request.json()) as Record<string, unknown>, 'employee')),
  http.patch(`${API}/me/career/plan/goals/:id`, async ({ params, request }) => {
    const f = findGoal(String(params.id));
    if (!f) return mockErr(404, 'not_found', 'Goal not found');
    const b = (await request.json()) as Record<string, unknown>;
    const { course_id, perf_goal_id, ...rest } = b;
    Object.assign(f.goal, rest);
    if ('course_id' in b) f.goal.course = course_id && COURSES[course_id as string] ? { id: course_id as string, ...COURSES[course_id as string]! } : null;
    if ('perf_goal_id' in b) f.goal.perf_goal = perf_goal_id && PERF[perf_goal_id as string] ? { id: perf_goal_id as string, title: PERF[perf_goal_id as string]! } : null;
    return HttpResponse.json({ data: f.goal });
  }),
  http.delete(`${API}/me/career/plan/goals/:id`, ({ params }) => {
    const f = findGoal(String(params.id));
    if (f) f.plan.goals = f.plan.goals.filter((g) => g.id !== params.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${API}/me/career/plan/goals/:id/comments`, async ({ params, request }) => {
    const f = findGoal(String(params.id));
    if (!f) return mockErr(404, 'not_found', 'Goal not found');
    const b = (await request.json()) as { body?: string };
    if (!b.body) return mockErr(422, 'validation_failed', 'Invalid', { fields: { body: 'is required' } });
    const c = { id: mockId('cm'), author_name: 'You', body: b.body, created_at: '2026-12-08T09:00:00Z' };
    f.goal.comments.push(c);
    return HttpResponse.json({ data: c }, { status: 201 });
  }),

  /* manager */
  http.get(`${API}/team/career`, () =>
    mockPage(
      team.map((t) => ({
        employee_id: t.employee_id,
        name: t.name,
        job_title: t.level,
        family: { id: 'fam-eng', name: 'Engineering' },
        level: { id: t.level_id, title: t.level, rank: 1 },
        plan_status: plans[t.employee_id]?.status ?? null,
        checkin_status: plans[t.employee_id]?.status === 'active' ? (checkins[t.employee_id]?.[0]?.status ?? 'open') : null,
        goals: {
          total: plans[t.employee_id]?.goals.length ?? 0,
          agreed: plans[t.employee_id]?.goals.filter((g) => g.agreed).length ?? 0,
          done: plans[t.employee_id]?.goals.filter((g) => g.status === 'done').length ?? 0,
        },
        readiness: t.readiness,
        plan_due: '2026-12-31',
        plan_overdue: t.employee_id === 'e-11',
      })),
    ),
  ),
  http.get(`${API}/team/career/:id`, ({ params }) => {
    const t = team.find((x) => x.employee_id === params.id);
    if (!t) return mockErr(404, 'not_found', 'Employee not found');
    return HttpResponse.json({ data: { ...careerFor(t.employee_id, t.level_id, t.name), readiness: t.readiness } });
  }),
  http.post(`${API}/team/career/:id/plan/goals`, async ({ params, request }) => {
    if (!team.some((x) => x.employee_id === params.id)) return mockErr(404, 'not_found', 'Employee not found');
    return addGoal(String(params.id), (await request.json()) as Record<string, unknown>, 'manager');
  }),
  http.post(`${API}/team/career/:id/plan/goals/:goalId/agree`, ({ params }) => {
    const g = plans[String(params.id)]?.goals.find((x) => x.id === params.goalId);
    if (!g) return mockErr(404, 'not_found', 'Goal not found');
    g.agreed = true;
    return HttpResponse.json({ data: g });
  }),
  http.post(`${API}/team/career/:id/plan/goals/:goalId/comments`, async ({ params, request }) => {
    const g = plans[String(params.id)]?.goals.find((x) => x.id === params.goalId);
    if (!g) return mockErr(404, 'not_found', 'Goal not found');
    const b = (await request.json()) as { body?: string };
    if (!b.body) return mockErr(422, 'validation_failed', 'Invalid', { fields: { body: 'is required' } });
    const c = { id: mockId('cm'), author_name: 'You', body: b.body, created_at: '2026-12-08T09:00:00Z' };
    g.comments.push(c);
    return HttpResponse.json({ data: c }, { status: 201 });
  }),

  /* check-ins and settings */
  http.get(`${API}/me/career/checkins`, () => HttpResponse.json({ data: checkins.me ?? [] })),
  http.post(`${API}/me/career/plan/checkins/:period/confirm`, async ({ params, request }) =>
    confirmCheckin('me', 'employee', String(params.period), ((await request.json().catch(() => ({}))) as { note?: string }).note, 'You'),
  ),
  http.get(`${API}/team/career/:id/checkins`, ({ params }) =>
    checkins[String(params.id)] ? HttpResponse.json({ data: checkins[String(params.id)] }) : mockErr(404, 'not_found', 'Employee not found'),
  ),
  http.post(`${API}/team/career/:id/plan/checkins/:period/confirm`, async ({ params, request }) =>
    confirmCheckin(String(params.id), 'manager', String(params.period), ((await request.json().catch(() => ({}))) as { note?: string }).note, 'You'),
  ),
  http.get(`${API}/admin/career/employees/:id/checkins`, ({ params }) =>
    checkins[String(params.id)] ? HttpResponse.json({ data: checkins[String(params.id)] }) : mockErr(404, 'not_found', 'Employee not found'),
  ),
  http.post(`${API}/admin/career/employees/:id/checkins/:period/hr-confirm`, async ({ params, request }) =>
    confirmCheckin(String(params.id), 'hr', String(params.period), ((await request.json().catch(() => ({}))) as { note?: string }).note, 'HR admin'),
  ),
  http.get(`${API}/admin/career/settings`, () => HttpResponse.json({ data: settings })),
  http.put(`${API}/admin/career/settings`, async ({ request }) => {
    const b = (await request.json()) as { plan_due_date?: string | null };
    settings = { plan_due_date: b.plan_due_date ?? null, updated_by_name: 'HR admin', updated_at: '2026-12-09T09:00:00Z' };
    return HttpResponse.json({ data: settings });
  }),
];

/** Test helper: seed a team member's plan. */
export function seedTeamPlan(id: string, goals: MockGoal[]) {
  plans[id] = { id: `plan-${id}`, status: 'active', goals };
}
