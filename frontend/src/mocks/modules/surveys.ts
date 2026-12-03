import { http, HttpResponse } from 'msw';
import { API, mockErr, mockId, mockPage } from './ops-util';

interface Survey {
  id: string;
  title: string;
  status: string;
  anonymous: boolean;
  responses: number;
  response_rate?: number;
}
const surveys: Survey[] = [
  { id: 'sv-1', title: 'Pulse: December', status: 'live', anonymous: true, responses: 2, response_rate: 1 },
  {
    id: 'sv-2',
    title: 'Q3 engagement',
    status: 'closed',
    anonymous: true,
    responses: 225,
    response_rate: 84,
  },
  { id: 'sv-3', title: 'Draft survey', status: 'draft', anonymous: false, responses: 0 },
];

export const surveysHandlers = [
  http.get(`${API}/admin/surveys`, () => mockPage(surveys)),
  http.post(`${API}/admin/surveys`, async ({ request }) => {
    const b = (await request.json()) as { title?: string; anonymous?: boolean };
    if (!b.title) return mockErr(422, 'validation_failed', 'Invalid', { fields: { title: 'is required' } });
    const s: Survey = {
      id: mockId('sv'),
      title: b.title,
      status: 'draft',
      anonymous: !!b.anonymous,
      responses: 0,
    };
    surveys.unshift(s);
    return HttpResponse.json({ data: s }, { status: 201 });
  }),
  http.post(`${API}/admin/surveys/:id/:action`, ({ params }) => {
    const s = surveys.find((x) => x.id === params.id);
    if (!s) return mockErr(404, 'not_found', 'Survey not found');
    s.status = params.action === 'launch' ? 'live' : 'closed';
    return HttpResponse.json({ data: s });
  }),
  http.get(`${API}/admin/surveys/enps`, () =>
    HttpResponse.json({
      score: 38,
      previous_score: 32,
      promoters: 140,
      passives: 60,
      detractors: 25,
      responses: 225,
    }),
  ),
  http.get(`${API}/admin/surveys/:id/results`, ({ params }) => {
    const s = surveys.find((x) => x.id === params.id);
    if (!s) return mockErr(404, 'not_found', 'Survey not found');
    if (s.responses < 5)
      return HttpResponse.json({ responses: s.responses, min_cohort: 5, suppressed: true });
    return HttpResponse.json({
      responses: s.responses,
      invited: 268,
      response_rate: 84,
      min_cohort: 5,
      categories: [
        { name: 'Manager support', score: 84 },
        { name: 'Workload', score: 59 },
      ],
      questions: [{ id: 1, text: 'How supported do you feel?', average: 4.2, responses: s.responses }],
    });
  }),
];
