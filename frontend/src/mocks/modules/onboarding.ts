import { http, HttpResponse } from 'msw';

const API = '*/api/v1';

export const onboardingTasks = [
  {
    id: 'ot-1',
    title: 'Sign your employment contract',
    category: 'Before day one',
    due_date: '2026-12-05',
    complete: true,
  },
  { id: 'ot-2', title: 'Accept laptop CRY-LT-0418', category: 'IT', due_date: '2026-12-03', complete: false },
  {
    id: 'ot-3',
    title: 'Complete the AML and CFT refresher',
    category: 'Compliance',
    due_date: '2026-12-12',
    complete: false,
  },
  {
    id: 'ot-4',
    title: 'Choose your HMO plan',
    category: 'Benefits',
    due_date: '2026-12-15',
    complete: false,
  },
];

export const onboardingHandlers = [
  http.get(`${API}/me/onboarding`, () => HttpResponse.json({ data: onboardingTasks })),
  http.post(`${API}/me/onboarding/tasks/:id/complete`, ({ params }) => {
    const t = onboardingTasks.find((x) => x.id === params.id);
    if (!t)
      return HttpResponse.json(
        { error: { code: 'not_found', message: 'Task not found', details: {}, request_id: 'req_mock_ob' } },
        { status: 404 },
      );
    t.complete = true;
    return new HttpResponse(null, { status: 204 });
  }),
];
