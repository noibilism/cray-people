import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderView } from '@/components/employee/selfservice/test-utils';
import { careerHandlers, mockCheckin, resetCareerMock, seedTeamPlan, setCareerMapped, setCheckins, setMyPlanDue } from '@/mocks/modules/career';
import { setupMockApi } from '@/test/msw';
import { pickOption } from '@/test/combobox';
import { CareerCard } from './CareerCard';
import { CareerView } from './CareerView';
import { TeamCareerView } from './TeamCareerView';

vi.mock('next/navigation', async () => (await import('@/features/test-utils')).navigationMock);
const server = setupMockApi();
beforeEach(() => {
  resetCareerMock();
  server.use(...careerHandlers);
});

const emptyGoal = {
  description: '',
  target_date: null,
  status: 'not_started',
  course: null,
  perf_goal: null,
  comments: [],
};

describe('CareerView (employee)', () => {
  it('tells an unmapped employee that HR has not set their level', async () => {
    setCareerMapped(false);
    renderView(<CareerView />);
    expect(await screen.findByTestId('career-unmapped')).toHaveTextContent('HR has not set your level yet');
    expect(screen.queryByTestId('plan-section')).toBeNull();
  });

  it('shows family, grade, level, the ladder and what the next level asks', async () => {
    renderView(<CareerView />);
    expect(await screen.findByTestId('career-mapped')).toBeInTheDocument();
    expect(screen.getByTestId('career-family')).toHaveTextContent('Engineering');
    expect(screen.getByTestId('career-grade')).toHaveTextContent('G3');
    expect(screen.getByTestId('career-level')).toHaveTextContent('Engineer II');
    const steps = screen.getAllByTestId('ladder-step');
    expect(steps.map((s) => s.textContent)).toEqual([
      expect.stringContaining('Senior Engineer'),
      expect.stringContaining('Engineer II'),
      expect.stringContaining('Engineer I'),
    ]);
    expect(steps.filter((s) => s.getAttribute('data-current') === 'true')).toHaveLength(1);
    expect(steps[1]).toHaveAttribute('aria-current', 'step');
    expect(screen.getByTestId('next-level-note')).toHaveTextContent('Leads a small project');
    const comps = screen.getAllByTestId('competency');
    expect(comps).toHaveLength(2);
    expect(comps[0]).toHaveTextContent('Owns delivery');
    expect(comps[0]).toHaveTextContent('Breaks a project into weekly steps');
  });

  it('labels who agreed to each goal and shows course progress', async () => {
    renderView(<CareerView />);
    const rows = await screen.findAllByTestId('row-career-goal');
    expect(within(rows[0] as HTMLElement).getByTestId('goal-agreement')).toHaveTextContent('Agreed by your manager');
    expect(within(rows[0] as HTMLElement).getByRole('progressbar', { name: /Data protection essentials/ })).toHaveAttribute('aria-valuenow', '60');
    expect(within(rows[0] as HTMLElement).getByTestId('goal-perf')).toHaveTextContent('Ship the payouts API');
    expect(within(rows[1] as HTMLElement).getByTestId('goal-agreement')).toHaveTextContent('Waiting for your manager');
  });

  it('never shows a readiness score to the employee', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({
          data: {
            mapped: true,
            family: 'Engineering',
            grade: 'G3',
            level: 'Engineer II',
            ladder: [{ id: 'a', title: 'Engineer II', grade: 'G3', rank: 2 }],
            readiness: { state: 'ready_to_discuss', reasons: ['Goals done'] },
            plan: null,
          },
        }),
      ),
    );
    renderView(<CareerView />);
    await screen.findByTestId('career-mapped');
    expect(screen.queryByTestId('readiness')).toBeNull();
    expect(document.body).not.toHaveTextContent(/readiness|ready to discuss/i);
  });

  it('highlights the flagged step on the whole ladder, lowest at the bottom', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({
          data: {
            family: { id: 'f', name: 'Banking' },
            grade: { id: 'g', name: 'Associate' },
            level: { id: 'b', title: 'Associate', rank: 2 },
            ladder: [
              { id: 'a', title: 'Junior Associate', grade: 'Associate', rank: 1, current: false },
              { id: 'b', title: 'Associate', grade: 'Associate', rank: 2, current: true },
              { id: 'c', title: 'Manager', grade: 'Manager', rank: 4, current: false },
            ],
            plan: null,
          },
        }),
      ),
    );
    renderView(<CareerView />);
    const steps = await screen.findAllByTestId('ladder-step');
    expect(steps.map((s) => s.textContent)).toEqual([
      expect.stringContaining('Manager'),
      expect.stringContaining('Associate'),
      expect.stringContaining('Junior Associate'),
    ]);
    expect(steps[1]).toHaveAttribute('data-current', 'true');
    expect(steps[1]).toHaveTextContent('You are here');
    expect(steps[2]).toHaveAttribute('data-current', 'false');
  });

  it('offers to activate a draft plan', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: { id: 'p', status: 'draft', goals: [], goal_limit: 4, can_add_goal: true } } }),
      ),
    );
    const patched = vi.fn();
    server.use(http.patch('*/api/v1/me/career/plan', async ({ request }) => { patched(await request.clone().json()); return HttpResponse.json({ data: { id: 'p', status: 'active', goals: [] } }); }));
    const user = userEvent.setup();
    renderView(<CareerView />);
    expect(await screen.findByTestId('plan-draft')).toHaveTextContent('check-ins with your manager start once it is active');
    await user.click(screen.getByTestId('btn-activate-plan'));
    await waitFor(() => expect(patched).toHaveBeenCalledWith({ status: 'active' }));
  });

  it('does not offer activation on an active plan', async () => {
    renderView(<CareerView />);
    await screen.findByTestId('career-mapped');
    expect(screen.queryByTestId('btn-activate-plan')).toBeNull();
  });

  it('starts a plan when there is none', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: null } }),
      ),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    const create = vi.fn();
    server.use(
      http.post('*/api/v1/me/career/plan', async ({ request }) => {
        create(await request.clone().json());
        return HttpResponse.json({ data: { id: 'p', status: 'active', goals: [] } }, { status: 201 });
      }),
    );
    await user.click(await screen.findByTestId('btn-create-plan'));
    // Only an active plan gets a quarterly check-in, so the plan starts active.
    await waitFor(() => expect(create).toHaveBeenCalledWith({ status: 'active' }));
  });

  it('adds a goal linked to a library course', async () => {
    const bodies: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/me/career/plan/goals', async ({ request }) => {
        bodies.push((await request.clone().json()) as Record<string, unknown>);
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    await screen.findAllByTestId('row-career-goal');
    await user.click(screen.getByTestId('btn-add-career-goal'));
    const dlg = await screen.findByTestId('dialog-career-goal');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-title')).toHaveTextContent('Enter a goal title');
    await user.type(within(dlg).getByTestId('field-title'), 'Understand payments');
    await pickOption(user, within(dlg).getByTestId('field-course'), 'Payments fundamentals');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-career-goal')).toHaveLength(3));
    expect(bodies[0]).toMatchObject({ title: 'Understand payments', course_id: 'c3' });
    const added = screen.getAllByTestId('row-career-goal')[2] as HTMLElement;
    expect(within(added).getByTestId('goal-course')).toHaveTextContent('Payments fundamentals');
    expect(within(added).getByTestId('goal-agreement')).toHaveTextContent('Waiting for your manager');
  });

  it('stops at four goals with a clear message', async () => {
    const goals = [1, 2, 3, 4].map((n) => ({ id: `g${n}`, title: `Goal ${n}`, proposed_by: 'employee', agreed: false, ...emptyGoal }));
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({
          data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: { id: 'p', status: 'active', goals } },
        }),
      ),
    );
    renderView(<CareerView />);
    expect(await screen.findAllByTestId('row-career-goal')).toHaveLength(4);
    expect(screen.getByTestId('btn-add-career-goal')).toBeDisabled();
    expect(screen.getByTestId('goal-cap')).toHaveTextContent('up to 4 goals');
  });

  it('shows the server message when the cap is hit anyway', async () => {
    server.use(
      http.post('*/api/v1/me/career/plan/goals', () =>
        HttpResponse.json(
          { error: { code: 'validation_failed', message: 'A plan can have up to 4 goals', details: {}, request_id: 'r' } },
          { status: 422 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    await screen.findAllByTestId('row-career-goal');
    await user.click(screen.getByTestId('btn-add-career-goal'));
    const dlg = await screen.findByTestId('dialog-career-goal');
    await user.type(within(dlg).getByTestId('field-title'), 'One too many');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('form-error')).toHaveTextContent('up to 4 goals');
  });

  it('posts a comment on a goal', async () => {
    const user = userEvent.setup();
    renderView(<CareerView />);
    const rows = await screen.findAllByTestId('row-career-goal');
    await user.click(within(rows[0] as HTMLElement).getByTestId('btn-comments'));
    expect(within(rows[0] as HTMLElement).getAllByTestId('comment')).toHaveLength(1);
    await user.type(within(rows[0] as HTMLElement).getByTestId('field-comment'), 'Starting next week');
    await user.click(within(rows[0] as HTMLElement).getByTestId('btn-post-comment'));
    await waitFor(() => expect(within(screen.getAllByTestId('row-career-goal')[0] as HTMLElement).getAllByTestId('comment')).toHaveLength(2));
  });

  it('shows an error state with retry', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Boom', details: {} } }, { status: 500 }),
      ),
    );
    renderView(<CareerView />);
    expect(await screen.findByText('Boom')).toBeInTheDocument();
  });
});

describe('CareerCard (Home)', () => {
  it('shows level and plan progress', async () => {
    renderView(<CareerCard />);
    const card = await screen.findByTestId('career-card');
    expect(card).toHaveTextContent('Engineer II');
    expect(screen.getByTestId('career-card-plan')).toHaveTextContent('0 of 2 plan goals done');
  });

  it('is hidden when the employee is not mapped', async () => {
    setCareerMapped(false);
    renderView(<CareerCard />);
    await new Promise((r) => setTimeout(r, 100));
    expect(screen.queryByTestId('career-card')).toBeNull();
  });
});

describe('TeamCareerView (manager)', () => {
  it('lists reports with level, plan, goal counts and an advisory readiness chip', async () => {
    const user = userEvent.setup();
    renderView(<TeamCareerView />);
    const rows = await screen.findAllByTestId('row-team-career');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent('Ife Adeyemi');
    expect(rows[0]).toHaveTextContent('Engineer II');
    expect(within(rows[0] as HTMLElement).getByTestId('team-goals')).toHaveTextContent('0 of 0 goals done');
    expect(within(rows[0] as HTMLElement).getByTestId('readiness-chip')).toHaveTextContent('Building');
    expect(within(rows[1] as HTMLElement).getByTestId('readiness-chip')).toHaveTextContent('Not enough data');
    expect(document.body).toHaveTextContent('Readiness is advice only. It changes no pay and no title.');
    await user.click(within(rows[0] as HTMLElement).getByRole('button', { name: /Readiness: Building/ }));
    expect(within(rows[0] as HTMLElement).getByTestId('readiness-reasons')).toHaveTextContent('1 of 2 goals done');
  });

  it('opens a person, agrees to an employee goal and comments', async () => {
    seedTeamPlan('e-10', [
      { id: 'tg-1', title: 'Learn Kubernetes', proposed_by: 'employee', agreed: false, ...emptyGoal, comments: [] },
    ]);
    const user = userEvent.setup();
    renderView(<TeamCareerView />);
    await user.click(await screen.findByRole('button', { name: 'Open Ife Adeyemi' }));
    const goal = await screen.findByTestId('row-career-goal');
    expect(within(goal).getByTestId('goal-agreement')).toHaveTextContent('Waiting for you');
    await user.click(within(goal).getByTestId('btn-agree'));
    await waitFor(() => expect(within(screen.getByTestId('row-career-goal')).getByTestId('goal-agreement')).toHaveTextContent('Agreed by you'));
    expect(screen.queryByTestId('btn-agree')).toBeNull();
    await user.click(within(screen.getByTestId('row-career-goal')).getByTestId('btn-comments'));
    await user.type(screen.getByTestId('field-comment'), 'Nice, book the course');
    await user.click(screen.getByTestId('btn-post-comment'));
    await waitFor(() => expect(screen.getAllByTestId('comment')).toHaveLength(1));
  });

  it('proposes a goal that is agreed on the manager side', async () => {
    const bodies: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/team/career/e-10/plan/goals', async ({ request }) => {
        bodies.push((await request.clone().json()) as Record<string, unknown>);
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderView(<TeamCareerView />);
    await user.click(await screen.findByRole('button', { name: 'Open Ife Adeyemi' }));
    await user.click(await screen.findByTestId('btn-add-career-goal'));
    const dlg = await screen.findByTestId('dialog-career-goal');
    expect(within(dlg).queryByTestId('field-perf-goal')).toBeNull();
    await user.type(within(dlg).getByTestId('field-title'), 'Run an incident review');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-career-goal')).toHaveLength(1));
    expect(bodies[0]).toMatchObject({ title: 'Run an incident review' });
    expect(screen.getByTestId('goal-agreement')).toHaveTextContent('Proposed by you');
  });

  it('shows an empty state with no reports', async () => {
    server.use(http.get('*/api/v1/team/career', () => HttpResponse.json({ data: [] })));
    renderView(<TeamCareerView />);
    expect(await screen.findByText('No reports to show')).toBeInTheDocument();
  });
});

describe('Quarterly check-in (employee)', () => {
  it('confirms the quarter after a dialog and ends on a final state', async () => {
    const bodies: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/me/career/plan/checkins/2026-Q4/confirm', async ({ request }) => {
        bodies.push((await request.clone().json()) as Record<string, unknown>);
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    const cur = await screen.findByTestId('checkin-current');
    expect(within(cur).getByTestId('checkin-period')).toHaveTextContent('Q4 2026');
    expect(within(cur).getByTestId('checkin-dates')).toHaveTextContent('01 Oct 2026 to 31 Dec 2026');
    expect(within(cur).getByTestId('checkin-status')).toHaveTextContent('Open');
    expect(screen.getAllByTestId('row-checkin-history')).toHaveLength(1);
    await user.type(within(cur).getByTestId('field-checkin-note'), 'Went through all goals');
    expect(within(cur).getByTestId('checkin-note-count')).toHaveTextContent('22 of 1000');
    await user.click(within(cur).getByTestId('btn-confirm-quarter'));
    const dlg = await screen.findByTestId('dialog-confirm');
    expect(dlg).toHaveTextContent('reviewed your plan goals with your manager');
    expect(dlg).toHaveTextContent('final once confirmed');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('checkin-status')).toHaveTextContent('Waiting for your manager'));
    expect(bodies).toEqual([{ note: 'Went through all goals' }]);
    expect(screen.queryByTestId('btn-confirm-quarter')).toBeNull();
    expect(screen.getByTestId('checkin-final')).toHaveTextContent('final');
    expect(screen.getByTestId('checkin-side-employee')).toHaveTextContent('Confirmed');
    expect(screen.getByTestId('checkin-side-manager')).toHaveTextContent('Not confirmed yet');
  });

  it('shows "Waiting for you" when the manager confirmed first and confirms with no note', async () => {
    setCheckins('me', [
      mockCheckin({
        id: 'ck-1',
        status: 'waiting_for_employee',
        manager: { confirmed: true, confirmed_at: '2026-11-05T09:00:00Z', by_name: 'Tunde Bello', note: 'Good progress' },
      }),
    ]);
    const bodies: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/me/career/plan/checkins/2026-Q4/confirm', async ({ request }) => {
        bodies.push((await request.clone().json()) as Record<string, unknown>);
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    expect(await screen.findByTestId('checkin-status')).toHaveTextContent('Waiting for you');
    expect(screen.getByTestId('checkin-side-manager')).toHaveTextContent('Tunde Bello');
    expect(screen.getByTestId('checkin-side-manager')).toHaveTextContent('Good progress');
    expect(screen.queryByTestId('row-checkin-history')).toBeNull();
    await user.click(screen.getByTestId('btn-confirm-quarter'));
    await user.click(within(await screen.findByTestId('dialog-confirm')).getByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('checkin-status')).toHaveTextContent('Confirmed'));
    expect(bodies).toEqual([{}]);
  });

  it('limits the note to 1000 characters', async () => {
    renderView(<CareerView />);
    const box = await screen.findByTestId('field-checkin-note');
    expect(box).toHaveAttribute('maxlength', '1000');
  });

  it('shows the server message when confirming fails', async () => {
    server.use(
      http.post('*/api/v1/me/career/plan/checkins/2026-Q4/confirm', () =>
        HttpResponse.json({ error: { code: 'conflict', message: 'This quarter is already confirmed', details: {}, request_id: 'r' } }, { status: 409 }),
      ),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    await user.click(await screen.findByTestId('btn-confirm-quarter'));
    await user.click(within(await screen.findByTestId('dialog-confirm')).getByTestId('btn-confirm'));
    expect(await screen.findByTestId('error-checkin')).toHaveTextContent('already confirmed');
    expect(screen.queryByTestId('dialog-confirm')).toBeNull();
  });

  it('shows an error state with retry when check-ins fail to load', async () => {
    server.use(http.get('*/api/v1/me/career/checkins', () => HttpResponse.json({ error: { code: 'internal', message: 'Check-ins are down', details: {} } }, { status: 500 })));
    renderView(<CareerView />);
    expect(await screen.findByTestId('checkin-error')).toHaveTextContent('Check-ins are down');
    expect(screen.getByTestId('btn-retry-checkin')).toBeInTheDocument();
    expect(screen.getByTestId('plan-section')).toBeInTheDocument();
  });

  it('shows an empty state when there are no check-ins', async () => {
    setCheckins('me', []);
    renderView(<CareerView />);
    expect(await screen.findByText('No check-in yet')).toBeInTheDocument();
  });
});

describe('Plan due banner (employee)', () => {
  it('shows nothing when no due date is set', async () => {
    renderView(<CareerView />);
    await screen.findByTestId('career-mapped');
    expect(screen.queryByTestId('plan-due-banner')).toBeNull();
    expect(screen.queryByTestId('plan-overdue-banner')).toBeNull();
  });

  it('says the plan is due by a date, and hides once a plan with a goal exists', async () => {
    setMyPlanDue('2026-12-31');
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: null, plan_due: '2026-12-31', plan_overdue: false } }),
      ),
    );
    const user = userEvent.setup();
    renderView(<CareerView />);
    const banner = await screen.findByTestId('plan-due-banner');
    expect(banner).toHaveTextContent('Your development plan is due by 31 Dec 2026');
    expect(screen.queryByTestId('plan-overdue-banner')).toBeNull();
    const create = vi.fn();
    server.use(
      http.post('*/api/v1/me/career/plan', () => {
        create();
        return HttpResponse.json({ data: { id: 'p', status: 'active', goals: [] } }, { status: 201 });
      }),
    );
    await user.click(within(banner).getByTestId('btn-banner-create-plan'));
    await waitFor(() => expect(create).toHaveBeenCalled());
  });

  it('shows the stronger overdue banner', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: null, plan_due: '2026-11-30', plan_overdue: true } }),
      ),
    );
    renderView(<CareerView />);
    const banner = await screen.findByTestId('plan-overdue-banner');
    expect(banner).toHaveTextContent('overdue');
    expect(banner).toHaveTextContent('30 Nov 2026');
    expect(banner).toHaveAttribute('role', 'alert');
    expect(screen.queryByTestId('plan-due-banner')).toBeNull();
    expect(screen.getByTestId('btn-banner-create-plan')).toBeInTheDocument();
  });

  it('is hidden when the plan already has a goal', async () => {
    setMyPlanDue('2026-11-30', true);
    renderView(<CareerView />);
    await screen.findAllByTestId('row-career-goal');
    expect(screen.queryByTestId('plan-overdue-banner')).toBeNull();
    expect(screen.queryByTestId('plan-due-banner')).toBeNull();
  });

  it('shows the due line and an open check-in hint on the home card', async () => {
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: null, plan_due: '2026-12-31', plan_overdue: false } }),
      ),
    );
    renderView(<CareerCard />);
    expect(await screen.findByTestId('career-card-due')).toHaveTextContent('due by 31 Dec 2026');
    expect(await screen.findByTestId('career-card-checkin')).toHaveTextContent('Open check-in');
  });

  it('shows the overdue line on the home card and no check-in hint once confirmed', async () => {
    setCheckins('me', [mockCheckin({ id: 'c', status: 'confirmed' })]);
    server.use(
      http.get('*/api/v1/me/career', () =>
        HttpResponse.json({ data: { mapped: true, family: 'Engineering', grade: 'G3', level: 'Engineer II', ladder: [], plan: null, plan_due: '2026-11-30', plan_overdue: true } }),
      ),
    );
    renderView(<CareerCard />);
    expect(await screen.findByTestId('career-card-overdue')).toHaveTextContent('overdue');
    await waitFor(() => expect(screen.queryByTestId('career-card-checkin')).toBeNull());
  });
});

describe('Quarterly check-in (manager)', () => {
  it('shows check-in and overdue chips per report', async () => {
    renderView(<TeamCareerView />);
    const rows = await screen.findAllByTestId('row-team-career');
    await waitFor(() => expect(within(rows[0] as HTMLElement).getByTestId('team-checkin')).toHaveTextContent('Check-in: Open'));
    expect(within(rows[0] as HTMLElement).queryByTestId('team-plan-overdue')).toBeNull();
    expect(within(rows[1] as HTMLElement).getByTestId('team-plan-overdue')).toHaveTextContent('Plan overdue');
  });

  it('makes no check-in request per report when the list carries checkin_status', async () => {
    const asked = vi.fn();
    server.use(http.get('*/api/v1/team/career/:id/checkins', () => { asked(); return HttpResponse.json({ data: [] }); }));
    renderView(<TeamCareerView />);
    const rows = await screen.findAllByTestId('row-team-career');
    expect(within(rows[0] as HTMLElement).getByTestId('team-checkin')).toHaveTextContent('Check-in: Open');
    // a report without an active plan says None at once
    expect(within(rows[1] as HTMLElement).getByTestId('team-checkin')).toHaveTextContent('Check-in: None');
    expect(asked).not.toHaveBeenCalled();
  });

  it('uses the check-in status on the list row when the API sends it', async () => {
    server.use(
      http.get('*/api/v1/team/career', () =>
        HttpResponse.json({ data: [{ employee_id: 'e-10', name: 'Ife Adeyemi', checkin_status: 'waiting_for_manager' }] }),
      ),
    );
    renderView(<TeamCareerView />);
    expect(await screen.findByTestId('team-checkin')).toHaveTextContent('Waiting for you');
  });

  it('confirms the quarter as the manager from the person view', async () => {
    const bodies: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/team/career/e-10/plan/checkins/2026-Q4/confirm', async ({ request }) => {
        bodies.push((await request.clone().json()) as Record<string, unknown>);
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderView(<TeamCareerView />);
    await user.click(await screen.findByRole('button', { name: 'Open Ife Adeyemi' }));
    const cur = await screen.findByTestId('checkin-current');
    await user.type(within(cur).getByTestId('field-checkin-note'), 'Reviewed together');
    await user.click(within(cur).getByTestId('btn-confirm-quarter'));
    const dlg = await screen.findByTestId('dialog-confirm');
    expect(dlg).toHaveTextContent('reviewed the plan goals with the employee');
    expect(dlg).toHaveTextContent('no pay or title');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('checkin-status')).toHaveTextContent('Waiting for the employee'));
    expect(bodies).toEqual([{ note: 'Reviewed together' }]);
    expect(screen.queryByTestId('btn-confirm-quarter')).toBeNull();
    expect(screen.getByTestId('checkin-side-manager')).toHaveTextContent('Confirmed');
  });
});
