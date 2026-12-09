import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderAdmin } from '@/features/ops/testing';
import { careerHandlers, resetCareerMock, setCheckins, mockCheckin } from '@/mocks/modules/career';
import { setupMockApi } from '@/test/msw';
import { CareerAdminView } from './CareerAdminView';
import { PersonCareerView } from './PersonCareerView';

vi.mock('next/navigation', () => ({ usePathname: () => '/admin/career' }));
const server = setupMockApi();
beforeEach(() => {
  resetCareerMock();
  server.use(...careerHandlers);
});
const PERMS = ['career:manage'];

describe('Career admin: ladders', () => {
  it('lists families, grade bands with levels, notes and competencies', async () => {
    renderAdmin(<CareerAdminView />, PERMS);
    expect(await screen.findAllByTestId('row-family')).toHaveLength(2);
    const g4 = (await screen.findAllByTestId('grade-band')).find((b) => b.getAttribute('data-grade') === 'G4') as HTMLElement;
    expect(within(g4).getByText('Senior Engineer')).toBeInTheDocument();
    expect(within(g4).getByTestId('level-note')).toHaveTextContent('Leads a small project');
    expect(await within(g4).findAllByTestId('row-competency')).toHaveLength(2);
  });

  it('explains what to do first when there are no families', async () => {
    server.use(http.get('*/api/v1/admin/career/families', () => HttpResponse.json({ data: [] })));
    renderAdmin(<CareerAdminView />, PERMS);
    expect(await screen.findByTestId('empty-families')).toHaveTextContent('Start with a job family');
  });

  it('adds a family and validates the name', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await screen.findAllByTestId('row-family');
    await user.click(screen.getByTestId('btn-add-family'));
    const dlg = await screen.findByTestId('dialog-career-family');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-name')).toHaveTextContent('Enter a name');
    await user.type(within(dlg).getByTestId('field-name'), 'Finance');
    await user.type(within(dlg).getByTestId('field-code'), 'FIN');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-family')).toHaveLength(3));
    expect(screen.getAllByTestId('row-family')[2]).toHaveTextContent('Finance');
  });

  it('adds a level to a grade band', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    const g5 = (await screen.findAllByTestId('grade-band')).find((b) => b.getAttribute('data-grade') === 'G5') as HTMLElement;
    expect(within(g5).getByTestId('empty-levels')).toBeInTheDocument();
    await user.click(within(g5.closest('section') as HTMLElement).getAllByTestId('btn-add-level').at(-1) as HTMLElement);
    const dlg = await screen.findByTestId('dialog-career-level');
    await user.type(within(dlg).getByTestId('field-title'), 'Staff Engineer');
    await user.click(within(dlg).getByTestId('btn-submit'));
    // The band moves out of the "no levels yet" group once it has a level, so look it up again.
    const find = () => screen.getAllByTestId('grade-band').find((b) => b.getAttribute('data-grade') === 'G5') as HTMLElement;
    await waitFor(() => expect(within(find()).getAllByTestId('row-level')).toHaveLength(1));
    expect(within(find()).getByTestId('row-level')).toHaveTextContent('Staff Engineer');
  });

  it('adds a competency with an example behaviour', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    const g4 = (await screen.findAllByTestId('grade-band')).find((b) => b.getAttribute('data-grade') === 'G4') as HTMLElement;
    await within(g4).findAllByTestId('row-competency');
    await user.click(within(g4).getByTestId('btn-add-competency'));
    const dlg = await screen.findByTestId('dialog-career-competency');
    await user.type(within(dlg).getByTestId('field-title'), 'Plans ahead');
    await user.type(within(dlg).getByTestId('field-example_behaviour'), 'Sends a weekly plan.');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(within(g4).getAllByTestId('row-competency')).toHaveLength(3));
    expect(within(g4).getAllByTestId('row-competency')[2]).toHaveTextContent('Plans ahead');
  });

  it('saves a one line note for a title', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    const g3 = (await screen.findAllByTestId('grade-band')).find((b) => b.getAttribute('data-grade') === 'G3') as HTMLElement;
    await user.click(within(g3).getAllByTestId('btn-edit-note')[0] as HTMLElement);
    const dlg = await screen.findByTestId('dialog-career-note');
    await user.type(within(dlg).getByTestId('field-note'), 'Learns the codebase.');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(within(g3).getAllByTestId('level-note')[0]).toHaveTextContent('Learns the codebase.'));
  });

  it('hides the editing buttons without career:manage', async () => {
    renderAdmin(<CareerAdminView />, ['reports:read']);
    await screen.findAllByTestId('row-family');
    expect(screen.queryByTestId('btn-add-family')).toBeNull();
  });
});

describe('Career admin: people', () => {
  it('maps several people in bulk, warns about a grade mismatch and shows a result per person', async () => {
    const bodies: unknown[] = [];
    server.use(
      http.post('*/api/v1/admin/career/map', async ({ request }) => {
        bodies.push(await request.clone().json());
        return HttpResponse.json({
          data: {
            results: [
              { employee_id: 'p-2', result: 'mapped', warning: 'Employee grade is G4, this level is in G3' },
              { employee_id: 'p-3', result: 'mapped' },
            ],
            summary: { mapped: 2, unchanged: 0, not_found: 0, warnings: 1 },
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-people'));
    const rows = await screen.findAllByTestId('row-career-people');
    expect(rows).toHaveLength(3);
    expect(screen.getByTestId('btn-map')).toBeDisabled();
    await user.click(within(rows[1] as HTMLElement).getByTestId('select-row'));
    await user.click(within(rows[2] as HTMLElement).getByTestId('select-row'));
    await user.click(screen.getByTestId('btn-map'));
    const dlg = await screen.findByTestId('dialog-career-map');
    await user.selectOptions(await within(dlg).findByTestId('field-family_id'), 'fam-eng');
    await waitFor(() => expect(within(dlg).getByRole('option', { name: 'Engineer I (G3)' })).toBeInTheDocument());
    await user.selectOptions(within(dlg).getByTestId('field-level_id'), 'lv-e1');
    expect(within(dlg).getByTestId('map-grade-warning')).toHaveTextContent('Daniel Asante (G4)');
    expect(within(dlg).getByTestId('map-grade-warning')).not.toHaveTextContent('Tunde');
    await user.click(within(dlg).getByTestId('btn-submit'));
    const results = await within(dlg).findAllByTestId('row-map-result');
    expect(results).toHaveLength(2);
    expect(bodies).toEqual([{ employee_ids: ['p-2', 'p-3'], family_id: 'fam-eng', level_id: 'lv-e1' }]);
    expect(within(results[0] as HTMLElement).getByTestId('map-result-warning')).toHaveTextContent('G4');
    expect(within(results[1] as HTMLElement).queryByTestId('map-result-warning')).toBeNull();
  });

  it('requires a family and level', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-people'));
    const rows = await screen.findAllByTestId('row-career-people');
    await user.click(within(rows[0] as HTMLElement).getByTestId('select-row'));
    await user.click(screen.getByTestId('btn-map'));
    const dlg = await screen.findByTestId('dialog-career-map');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-family_id')).toBeInTheDocument();
    expect(within(dlg).getByTestId('error-level_id')).toBeInTheDocument();
  });

  it('filters to people who are not mapped and links to the HR career view', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-people'));
    await screen.findAllByTestId('row-career-people');
    await user.click(screen.getByTestId('filter-unmapped'));
    await waitFor(() => expect(screen.getAllByTestId('row-career-people')).toHaveLength(2));
    expect(screen.getAllByTestId('link-career-person')[0]).toHaveAttribute('href', '/admin/career/employees/p-2');
  });
});

describe('Career admin: coverage', () => {
  it('shows totals and a plain labelled row per entity', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-coverage'));
    expect(await screen.findByTestId('kpi-mapped')).toHaveTextContent('80');
    expect(screen.getByTestId('kpi-mapped')).toHaveTextContent('of 150 people');
    expect(screen.getByTestId('kpi-completed')).toHaveTextContent('12');
    const rows = await screen.findAllByTestId('row-career-coverage');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent('Cray Nigeria');
    expect(screen.getByRole('columnheader', { name: 'Goals with course' })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'Courses done' })).toBeInTheDocument();
  });

  it('shows an error state', async () => {
    server.use(
      http.get('*/api/v1/admin/career/coverage', () =>
        HttpResponse.json({ error: { code: 'internal', message: 'Boom', details: {} } }, { status: 500 }),
      ),
    );
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-coverage'));
    expect(await screen.findByText('Boom')).toBeInTheDocument();
  });
});

describe('Career admin: one person', () => {
  it('shows the HR view with readiness advice and a read only plan', async () => {
    renderAdmin(<PersonCareerView id="e-10" />, PERMS);
    expect(await screen.findByTestId('career-detail')).toBeInTheDocument();
    expect(screen.getByTestId('readiness-chip')).toHaveTextContent('Building');
    expect(screen.getByTestId('readiness-note')).toHaveTextContent('advice only');
    expect(screen.queryByTestId('btn-add-career-goal')).toBeNull();
  });
});

describe('Career admin: plans due by', () => {
  it('shows who may change it, saves a date and clears it', async () => {
    const bodies: unknown[] = [];
    server.use(
      http.put('*/api/v1/admin/career/settings', async ({ request }) => {
        bodies.push(await request.clone().json());
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-coverage'));
    const ctl = await screen.findByTestId('plan-due-control');
    expect(within(ctl).getByTestId('plan-due-who')).toHaveTextContent('Only people with career manage access can change it');
    expect(within(ctl).getByTestId('plan-due-who')).toHaveTextContent('No date set');
    expect(within(ctl).getByTestId('btn-save-plan-due')).toBeDisabled();
    await user.type(within(ctl).getByTestId('field-plan-due-date'), '2026-12-31');
    await user.click(within(ctl).getByTestId('btn-save-plan-due'));
    await waitFor(() => expect(within(screen.getByTestId('plan-due-control')).getByTestId('plan-due-who')).toHaveTextContent('Currently 31 Dec 2026'));
    expect(bodies).toEqual([{ plan_due_date: '2026-12-31' }]);
    expect(screen.getByTestId('plan-due-who')).toHaveTextContent('Last changed by HR admin');
    await user.click(screen.getByTestId('btn-clear-plan-due'));
    await waitFor(() => expect(screen.getByTestId('plan-due-who')).toHaveTextContent('No date set'));
    expect(bodies[1]).toEqual({ plan_due_date: null });
  });

  it('hides the save button without career manage access', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, ['career:read']);
    await user.click(await screen.findByTestId('tab-coverage'));
    await screen.findByTestId('plan-due-control');
    expect(screen.queryByTestId('btn-save-plan-due')).toBeNull();
  });

  it('shows an overdue KPI and column', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-coverage'));
    expect(await screen.findByTestId('kpi-overdue')).toHaveTextContent('7');
    expect(screen.getByRole('columnheader', { name: 'Overdue' })).toBeInTheDocument();
  });
});

describe('Career admin: overdue plan filter', () => {
  it('shows a chip on overdue rows and filters to them', async () => {
    const user = userEvent.setup();
    renderAdmin(<CareerAdminView />, PERMS);
    await user.click(await screen.findByTestId('tab-people'));
    expect(await screen.findAllByTestId('row-career-people')).toHaveLength(3);
    expect(screen.getAllByTestId('chip-plan-overdue')).toHaveLength(1);
    await user.click(screen.getByTestId('filter-overdue'));
    const rows = screen.getAllByTestId('row-career-people');
    expect(rows).toHaveLength(1);
    expect(rows[0]).toHaveTextContent('Daniel Asante');
  });
});

describe('Career admin: HR check-in', () => {
  it('shows history and records an HR confirm with a note', async () => {
    const bodies: Record<string, unknown>[] = [];
    server.use(
      http.post('*/api/v1/admin/career/employees/e-10/checkins/2026-Q4/hr-confirm', async ({ request }) => {
        bodies.push((await request.clone().json()) as Record<string, unknown>);
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderAdmin(<PersonCareerView id="e-10" />, PERMS);
    const cur = await screen.findByTestId('checkin-current');
    expect(screen.getAllByTestId('row-checkin-history')).toHaveLength(1);
    expect(screen.getByTestId('history-status')).toHaveTextContent('Confirmed');
    expect(within(cur).getByTestId('checkin-status')).toHaveTextContent('Open');
    await user.type(within(cur).getByTestId('field-checkin-note'), 'Discussed on 5 Dec');
    await user.click(within(cur).getByTestId('btn-confirm-quarter'));
    const dlg = await screen.findByTestId('dialog-confirm');
    expect(dlg).toHaveTextContent('records that the discussion happened');
    expect(dlg).toHaveTextContent('changes nothing else');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(screen.getByTestId('checkin-side-hr')).toHaveTextContent('Confirmed'));
    expect(bodies).toEqual([{ note: 'Discussed on 5 Dec' }]);
    expect(screen.queryByTestId('btn-confirm-quarter')).toBeNull();
  });

  it('hides the HR confirm action without career manage access', async () => {
    renderAdmin(<PersonCareerView id="e-10" />, ['career:read']);
    await screen.findByTestId('checkin-current');
    expect(screen.queryByTestId('btn-confirm-quarter')).toBeNull();
  });

  it('shows a confirmed quarter as final', async () => {
    setCheckins('e-10', [mockCheckin({ id: 'c', status: 'confirmed' })]);
    renderAdmin(<PersonCareerView id="e-10" />, PERMS);
    await screen.findByTestId('checkin-current');
    expect(screen.getByTestId('checkin-final')).toHaveTextContent('confirmed and final');
  });
});
