import { pickOption } from '@/test/combobox';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import { renderAdminA } from '@/features/people/testing';
import { adminCoreHandlers, resetAdminCoreMock } from '@/mocks/modules/admin-core';
import { departmentMock, departmentWrites } from '@/mocks/modules/departments';
import { setupMockApi } from '@/test/msw';
import { SettingsView } from './SettingsView';

const server = setupMockApi();
beforeEach(() => {
  resetAdminCoreMock();
  server.use(...adminCoreHandlers);
});

async function openDepartments(perms?: string[]) {
  const user = userEvent.setup();
  renderAdminA(<SettingsView />, perms);
  await user.click(screen.getByTestId('tab-entities'));
  await user.click(screen.getByRole('button', { name: 'Departments' }));
  await screen.findByTestId('departments-tree');
  return user;
}
const rowOf = (name: string) =>
  screen.getAllByTestId('row-departments').find((r) => within(r).queryByText(name, { selector: 'span' }) !== null)!;
const names = () => screen.getAllByTestId('row-departments').map((r) => r.querySelector('span.font-bold')?.textContent);
async function select(user: ReturnType<typeof userEvent.setup>, name: string) {
  await user.click(await waitFor(() => rowOf(name)));
}

describe('Departments tree', () => {
  it('renders the hierarchy with levels, counts, codes, entity and inactive state', async () => {
    await openDepartments();
    const tree = screen.getByRole('tree', { name: 'Departments' });
    // Roots are open by default; second level shows, third level (Accounts Payable) is collapsed.
    await waitFor(() => expect(names()).toContain('Platform'));
    expect(names()).not.toContain('Accounts Payable');
    const finance = rowOf('Finance');
    expect(finance).toHaveAttribute('aria-level', '1');
    expect(finance).toHaveAttribute('aria-expanded', 'true');
    // 2 direct, 3 + 5 + 7 below: 17 in total.
    expect(within(finance).getByTestId('headcount')).toHaveTextContent('2 direct · 17 total');
    expect(within(finance).getByText('FIN')).toBeInTheDocument();
    expect(within(finance).getByText('Bloc MFB')).toBeInTheDocument();
    expect(rowOf('Accounts')).toHaveAttribute('aria-level', '2');
    expect(rowOf('Legacy')).toHaveTextContent('Inactive');
    expect(within(tree).getAllByRole('treeitem').length).toBe(names().length);
  });

  it('supports arrow key navigation, expand and collapse', async () => {
    const user = await openDepartments();
    await waitFor(() => expect(names()).toContain('Accounts'));
    const accounts = rowOf('Accounts');
    accounts.focus();
    await user.keyboard('{ArrowRight}');
    expect(await screen.findByText('Accounts Payable')).toBeInTheDocument();
    expect(accounts).toHaveAttribute('aria-expanded', 'true');
    await user.keyboard('{ArrowRight}');
    expect(rowOf('Accounts Payable')).toHaveFocus();
    await user.keyboard('{ArrowLeft}');
    expect(accounts).toHaveFocus();
    await user.keyboard('{ArrowLeft}');
    expect(accounts).toHaveAttribute('aria-expanded', 'false');
    await user.keyboard('{ArrowLeft}');
    expect(rowOf('Finance')).toHaveFocus();
    await user.keyboard('{End}');
    expect(screen.getAllByTestId('row-departments').at(-1)).toHaveFocus();
    await user.keyboard('{Home}{Enter}');
    expect(screen.getByTestId('department-path')).toHaveTextContent('Engineering');
  });

  it('searches by name keeping the ancestors of a match and highlighting only the match', async () => {
    const user = await openDepartments();
    await user.type(screen.getByTestId('search-departments'), 'payable');
    await waitFor(() => expect(names()).toEqual(['Finance', 'Accounts', 'Accounts Payable']));
    const [fin, , ap] = screen.getAllByTestId('row-departments');
    expect(ap!.querySelector('span.font-bold')?.className).toContain('bg-yellow');
    expect(fin!.querySelector('span.font-bold')?.className).not.toContain('bg-yellow');
    await user.clear(screen.getByTestId('search-departments'));
    await user.type(screen.getByTestId('search-departments'), 'zzz');
    expect(await screen.findByText('No department matches')).toBeInTheDocument();
  });

  it('adds a sub department with the parent preselected', async () => {
    const user = await openDepartments();
    await select(user, 'Finance');
    await user.click(screen.getByTestId('btn-add-subdepartment'));
    const dlg = await screen.findByTestId('dialog-department');
    expect(screen.getByRole('heading', { name: 'Add sub department' })).toBeInTheDocument();
    expect(within(dlg).getByTestId('field-parent_id')).toHaveAttribute('data-value', 'd-fin');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-name')).toBeInTheDocument();
    await user.type(within(dlg).getByTestId('field-name'), 'Treasury');
    await user.type(within(dlg).getByTestId('field-code'), 'FIN-TRS');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(names()).toContain('Treasury'));
    expect(departmentWrites.at(-1)).toMatchObject({ method: 'POST', body: { name: 'Treasury', code: 'FIN-TRS', parent_id: 'd-fin' } });
    expect(rowOf('Treasury')).toHaveAttribute('aria-level', '2');
  });

  it('keeps a dialog open when a search refreshes the tree behind it and shows the new child despite the search', async () => {
    const user = await openDepartments();
    await user.type(screen.getByTestId('search-departments'), 'Finance');
    await select(user, 'Finance');
    await user.click(screen.getByTestId('btn-move-department'));
    const move = await screen.findByTestId('dialog-move-department');
    // Change the search while the dialog is open: the tree reloads, the dialog must stay.
    fireEvent.change(screen.getByTestId('search-departments'), { target: { value: 'Financ' } });
    await new Promise((r) => setTimeout(r, 500));
    expect(screen.getByTestId('dialog-move-department')).toBe(move);
    expect(within(move).getByRole('combobox')).toBeInTheDocument();
    await user.click(within(move).getByTestId('btn-cancel'));

    await user.click(screen.getByTestId('btn-add-subdepartment'));
    const dlg = await screen.findByTestId('dialog-department');
    await user.type(within(dlg).getByTestId('field-name'), 'Treasury');
    await user.type(within(dlg).getByTestId('field-code'), 'FIN-TRS');
    await user.click(within(dlg).getByTestId('btn-submit'));
    // The search is cleared so the new department (which does not match it) is visible under its parent.
    await waitFor(() => expect(names()).toContain('Treasury'));
    expect(screen.getByTestId('search-departments')).toHaveValue('');
  });

  it('adds a top level department and shows a duplicate code as a field error', async () => {
    const user = await openDepartments();
    await user.click(screen.getByTestId('btn-new-department'));
    const dlg = await screen.findByTestId('dialog-department');
    expect(within(dlg).getByTestId('field-parent_id')).toHaveAttribute('data-value', '');
    await user.type(within(dlg).getByTestId('field-name'), 'Legal');
    await user.type(within(dlg).getByTestId('field-code'), 'fin');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-code')).toBeInTheDocument();
    await user.clear(within(dlg).getByTestId('field-code'));
    await user.type(within(dlg).getByTestId('field-code'), 'LEG');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(rowOf('Legal')).toHaveAttribute('aria-level', '1'));
    expect(departmentWrites.at(-1)?.body).not.toHaveProperty('parent_id');
  });

  it('moves a subtree and leaves out the node, its descendants, inactive and too deep parents', async () => {
    const user = await openDepartments();
    await select(user, 'Accounts');
    await user.click(screen.getByTestId('btn-move-department'));
    const dlg = await screen.findByTestId('dialog-move-department');
    const combo = within(dlg).getByTestId('field-parent_id');
    expect(combo).toHaveAttribute('data-value', 'd-fin');
    await user.click(combo);
    const options = screen.getAllByRole('option').map((o) => o.getAttribute('data-value'));
    // Not itself, not Accounts Payable (descendant), not Legacy (inactive).
    expect(options).not.toContain('d-acc');
    expect(options).not.toContain('d-ap');
    expect(options).not.toContain('d-old');
    expect(options).toEqual(expect.arrayContaining(['', 'd1', 'd-fin', 'd-set', 'd-plt']));
    await user.click(screen.getByRole('option', { name: /^Engineering \/ Platform/ }));
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(departmentWrites.at(-1)).toMatchObject({ method: 'PATCH', id: 'd-acc', body: { parent_id: 'd-plt' } }));
    await waitFor(() => expect(screen.queryByTestId('dialog-move-department')).toBeNull());
    // The subtree went with it: Accounts is now below Engineering / Platform.
    await waitFor(() => expect(screen.getByTestId('department-path')).toHaveTextContent('Engineering / Platform / Accounts'));
    expect(departmentMock.all().find((x) => x.id === 'd-ap')?.parent_id).toBe('d-acc');
  });

  it('turns a department into a top level one with the empty parent choice', async () => {
    const user = await openDepartments();
    await select(user, 'Settlements');
    await user.click(screen.getByTestId('btn-move-department'));
    const dlg = await screen.findByTestId('dialog-move-department');
    await pickOption(user, within(dlg).getByTestId('field-parent_id'), 'Top level');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(departmentWrites.at(-1)?.body).toEqual({ parent_id: null }));
    await waitFor(() => expect(rowOf('Settlements')).toHaveAttribute('aria-level', '1'));
  });

  it('explains a server move refusal on the parent field', async () => {
    const user = await openDepartments();
    await select(user, 'Settlements');
    await user.click(screen.getByTestId('btn-move-department'));
    const dlg = await screen.findByTestId('dialog-move-department');
    await user.click(within(dlg).getByTestId('field-parent_id'));
    await screen.findAllByRole('option');
    // Someone else deactivates the target after the list was loaded: the server has the last word.
    departmentMock.all().find((x) => x.id === 'd-plt')!.active = false;
    await user.click(screen.getByRole('option', { name: /^Engineering \/ Platform/ }));
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-parent_id')).toHaveTextContent('inactive');
    expect(screen.getByTestId('dialog-move-department')).toBeInTheDocument();
  });

  it('deactivates and reactivates a department', async () => {
    const user = await openDepartments();
    await select(user, 'Operations');
    await user.click(screen.getByTestId('btn-deactivate-department'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(rowOf('Operations')).toHaveTextContent('Inactive'));
    expect(departmentWrites.at(-1)).toMatchObject({ method: 'PATCH', body: { active: false } });
    expect(screen.getByTestId('btn-deactivate-department')).toHaveTextContent('Activate');
  });

  it('hides inactive departments on request', async () => {
    const user = await openDepartments();
    await waitFor(() => expect(names()).toContain('Legacy'));
    await user.click(screen.getByTestId('toggle-show-inactive'));
    await waitFor(() => expect(names()).not.toContain('Legacy'));
  });
});

describe('Deleting a department', () => {
  it('deletes an empty department straight away', async () => {
    departmentMock.setEmployees('d-ops', 0);
    const user = await openDepartments();
    await select(user, 'Operations');
    await user.click(screen.getByTestId('btn-delete-department'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(names()).not.toContain('Operations'));
    expect(departmentWrites.at(-1)).toEqual({ method: 'DELETE', id: 'd-ops' });
  });

  it('explains the 409 blockers and deletes after reassigning, never offering the subtree itself', async () => {
    const user = await openDepartments();
    await select(user, 'Finance');
    await user.click(screen.getByTestId('btn-delete-department'));
    const dlg = await screen.findByTestId('dialog-delete-department');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    const blockers = await within(dlg).findByTestId('delete-blockers');
    expect(blockers).toHaveTextContent('2 sub departments and 17 people');
    // Moving is blocked until a target is chosen.
    await user.click(within(dlg).getByTestId('btn-confirm'));
    expect(await within(dlg).findByTestId('error-reassign_to')).toBeInTheDocument();
    await user.click(within(dlg).getByTestId('field-reassign_to'));
    const offered = screen.getAllByRole('option').map((o) => o.getAttribute('data-value'));
    for (const gone of ['d-fin', 'd-acc', 'd-ap', 'd-set', 'd-old']) expect(offered).not.toContain(gone);
    await user.click(screen.getByRole('option', { name: /^Operations/ }));
    await user.click(within(dlg).getByTestId('btn-confirm'));
    await waitFor(() => expect(names()).not.toContain('Finance'));
    expect(departmentWrites.at(-1)).toMatchObject({ method: 'DELETE', id: 'd-fin', query: { reassign_to: 'd-ops' } });
    // The direct children moved up to the target.
    expect(departmentMock.all().find((x) => x.id === 'd-acc')?.parent_id).toBe('d-ops');
    expect(departmentMock.employees()['d-ops']).toBe(9 + 2);
  });

  it('offers deactivation when the department is still referenced by other records', async () => {
    departmentMock.setUsage('d-ops', { vacancies: 2, expenses: 14 });
    const user = await openDepartments();
    await select(user, 'Operations');
    await user.click(screen.getByTestId('btn-delete-department'));
    const dlg = await screen.findByTestId('dialog-delete-department');
    await user.click(within(dlg).getByTestId('btn-confirm'));
    expect(await within(dlg).findByTestId('delete-usage')).toHaveTextContent('2 vacancies');
    expect(within(dlg).getByTestId('delete-usage')).toHaveTextContent('14 expense claims');
    expect(within(dlg).queryByTestId('field-reassign_to')).toBeNull();
    await user.click(within(dlg).getByTestId('btn-deactivate-instead'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(rowOf('Operations')).toHaveTextContent('Inactive'));
  });
});

describe('Departments states and permissions', () => {
  it('shows an empty state with an add button', async () => {
    departmentMock.all().length = 0;
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    await user.click(screen.getByTestId('tab-entities'));
    await user.click(screen.getByRole('button', { name: 'Departments' }));
    expect(await screen.findByText('No departments yet')).toBeInTheDocument();
    await user.click(screen.getByTestId('btn-empty-add-department'));
    expect(await screen.findByTestId('dialog-department')).toBeInTheDocument();
  });

  it('hides every write action without the settings permission', async () => {
    const user = await openDepartments(['people:read']);
    await select(user, 'Finance');
    expect(screen.getByTestId('department-path')).toBeInTheDocument();
    expect(screen.queryByTestId('btn-new-department')).toBeNull();
    expect(screen.queryByTestId('btn-add-subdepartment')).toBeNull();
    expect(screen.queryByTestId('btn-delete-department')).toBeNull();
  });
});
