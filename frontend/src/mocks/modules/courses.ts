import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

interface Course {
  id: string;
  title: string;
  category: string;
  status: string;
  assigned: number;
  completion_pct: number;
}
const courses: Course[] = [
  {
    id: 'co-1',
    title: 'Code of conduct',
    category: 'Compliance',
    status: 'published',
    assigned: 268,
    completion_pct: 96,
  },
  {
    id: 'co-2',
    title: 'Information security',
    category: 'Security',
    status: 'published',
    assigned: 268,
    completion_pct: 88,
  },
  {
    id: 'co-3',
    title: 'AML and CFT',
    category: 'Compliance',
    status: 'draft',
    assigned: 0,
    completion_pct: 0,
  },
];

export const coursesHandlers = [
  http.get(`${API}/admin/learning/courses`, () => mockPage(courses)),
  http.post(`${API}/admin/learning/courses`, async ({ request }) => {
    const b = (await request.json()) as { title?: string; category?: string };
    if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
    const c: Course = {
      id: mockId('co'),
      title: b.title,
      category: b.category ?? '',
      status: 'draft',
      assigned: 0,
      completion_pct: 0,
    };
    courses.unshift(c);
    return HttpResponse.json({ data: c }, { status: 201 });
  }),
  http.post(`${API}/admin/learning/courses/:id/content`, () =>
    HttpResponse.json({ ok: true }, { status: 201 }),
  ),
  http.patch(`${API}/admin/learning/courses/:id`, async ({ params, request }) => {
    const c = courses.find((x) => x.id === params.id);
    if (!c) return mockErr(404, 'not_found', 'Course not found');
    Object.assign(c, await request.json());
    return HttpResponse.json({ data: c });
  }),
  http.post(`${API}/admin/learning/assignments`, async ({ request }) => {
    const b = (await request.json()) as { course_id: string };
    const c = courses.find((x) => x.id === b.course_id);
    if (c) c.assigned += 10;
    return HttpResponse.json({ data: { id: mockId('as') } }, { status: 201 });
  }),
  http.get(`${API}/admin/learning/courses/:id/stats`, () =>
    HttpResponse.json({
      assigned: 268,
      completed: 240,
      in_progress: 17,
      overdue: 11,
      avg_score: 86,
      pass_rate: 94,
    }),
  ),
  http.get(`${API}/admin/learning/compliance`, () =>
    HttpResponse.json({
      courses: [
        { id: 'co-1', title: 'Code of conduct', assigned: 268, completion_pct: 96, overdue: 11 },
        { id: 'co-2', title: 'Information security', assigned: 268, completion_pct: 88, overdue: 32 },
      ],
      heatmap: {
        rows: ['Engineering', 'Compliance'],
        cols: ['Code of conduct', 'Information security'],
        values: [
          [98, 90],
          [95, 70],
        ],
      },
    }),
  ),
  http.get(`${API}/admin/departments`, () =>
    mockPage([
      { id: 'd1', name: 'Engineering' },
      { id: 'd2', name: 'Compliance' },
    ]),
  ),
  http.get(`${API}/admin/entities`, () =>
    mockPage([
      { id: 'e1', name: 'GPay Instant Solutions' },
      { id: 'e2', name: 'Bloc MFB' },
    ]),
  ),
  http.get(`${API}/admin/roles`, () => mockPage([{ id: 'r1', name: 'hr_admin' }])),
  http.get(`${API}/admin/people`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    const all = [
      { id: 'u-tunde', name: 'Tunde Bello', department: 'Operations' },
      { id: 'u-kwame', name: 'Kwame Mensah', department: 'Engineering' },
    ];
    return mockPage(all.filter((p) => p.name.toLowerCase().includes(q)));
  }),
];
