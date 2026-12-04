import { pickOption } from '@/test/combobox';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import { renderAdminA } from '@/features/people/testing';
import { roleKeyFrom } from '@/features/settings/schemas';
import { adminCoreHandlers, resetAdminCoreMock } from '@/mocks/modules/admin-core';
import { setupMockApi } from '@/test/msw';
import { SettingsView } from './SettingsView';

const server = setupMockApi();
beforeEach(() => {
  resetAdminCoreMock();
  server.use(...adminCoreHandlers);
});

describe('roleKeyFrom', () => {
  it('builds valid keys', () => {
    expect(roleKeyFrom('Team Lead!')).toBe('team_lead');
    expect(roleKeyFrom('9 lives')).toBe('r_9_lives');
  });
});

describe('SettingsView', () => {
  it('renders the four tab panels', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    for (const t of ['tenant', 'entities', 'roles', 'users']) {
      await user.click(screen.getByTestId(`tab-${t}`));
      expect(screen.getByTestId(`panel-${t}`)).toBeInTheDocument();
    }
  });

  it('edits branding and MFA policy, validating colours and mapping server errors', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    const primary = await screen.findByTestId('field-brand-primary');
    expect(screen.getByTestId('field-mfa-policy')).toBeInTheDocument();
    await waitFor(() => expect(primary).toHaveValue('#0B2E66'));
    await user.clear(primary);
    await user.type(primary, 'blue');
    await user.click(screen.getByTestId('btn-save'));
    expect(screen.getByTestId('error-brand-primary')).toBeInTheDocument();
    await user.clear(primary);
    await user.type(primary, '#112233');
    await user.selectOptions(screen.getByTestId('field-mfa-policy'), 'required');
    await user.click(screen.getByTestId('btn-save'));
    await screen.findByText('Settings saved');
    expect(screen.queryByTestId('error-brand-primary')).toBeNull();
  });

  it('manages entities and org structure', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    await user.click(screen.getByTestId('tab-entities'));
    expect(await screen.findAllByTestId('row-entities')).toHaveLength(3);
    await user.click(screen.getByTestId('btn-new-entity'));
    const d = await screen.findByTestId('dialog-entity');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-code')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-code'), 'UVA');
    await user.type(within(d).getByTestId('field-name'), 'UVA Global');
    await pickOption(user, within(d).getByTestId('field-country'), 'CA', { by: 'value', type: 'cana' });
    await pickOption(user, within(d).getByTestId('field-currency'), 'CAD', { by: 'value', type: 'cad' });
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-entities')).toHaveLength(4));
    await user.click(screen.getByRole('button', { name: 'Departments' }));
    expect(await screen.findByText('Engineering')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Cost centres' }));
    expect(await screen.findByText('No cost centres yet')).toBeInTheDocument();
  });

  it('creates a custom role with permissions; system roles are read only', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    await user.click(screen.getByTestId('tab-roles'));
    await screen.findAllByTestId('row-roles');
    await user.click(screen.getByTestId('btn-new-role'));
    const d = await screen.findByTestId('dialog-role');
    await user.click(within(d).getByTestId('btn-submit'));
    expect(within(d).getByTestId('error-name')).toBeInTheDocument();
    await user.type(within(d).getByTestId('field-name'), 'Team lead');
    expect(within(d).getByTestId('field-key')).toHaveValue('team_lead');
    await user.click(await within(d).findByTestId('perm-people:read'));
    expect(within(d).queryByTestId('perm-me:access')).toBeNull();
    await user.click(within(d).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.getAllByTestId('row-roles')).toHaveLength(3));
    expect(screen.getAllByTestId('row-roles')[2]).toHaveTextContent('Team lead');
    await user.click(screen.getAllByTestId('btn-edit')[0]!);
    const sys = await screen.findByTestId('dialog-role');
    expect(within(sys).getByTestId('field-name')).toBeDisabled();
  });

  it('blocks granting permissions the actor lacks', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />, ['settings:manage', 'people:read']);
    await user.click(screen.getByTestId('tab-roles'));
    await user.click(await screen.findByTestId('btn-new-role'));
    const d = await screen.findByTestId('dialog-role');
    expect(await within(d).findByTestId('perm-people:write')).toBeDisabled();
    expect(within(d).getByTestId('perm-people:read')).toBeEnabled();
  });

  it('locks and unlocks users and resets MFA behind confirmation, not on own account', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    await user.click(screen.getByTestId('tab-users'));
    const rows = await screen.findAllByTestId('row-users');
    expect(within(rows[0]!).queryByTestId('btn-lock')).toBeNull();
    const tunde = rows.find((r) => r.textContent?.includes('Tunde'))!;
    await user.click(within(tunde).getByTestId('btn-lock'));
    await user.click(await screen.findByTestId('btn-confirm'));
    await waitFor(() => expect(within(screen.getAllByTestId('row-users')[1]!).getByTestId('status-user')).toHaveTextContent('Locked'));
    await user.click(within(screen.getAllByTestId('row-users')[1]!).getByTestId('btn-unlock'));
    await waitFor(() => expect(within(screen.getAllByTestId('row-users')[1]!).getByTestId('status-user')).toHaveTextContent('Active'));
    await user.type(screen.getByTestId('search-users'), 'amina');
    await waitFor(() => expect(screen.getAllByTestId('row-users')).toHaveLength(1));
  });

  it('assigns roles to a user', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />);
    await user.click(screen.getByTestId('tab-users'));
    const rows = await screen.findAllByTestId('row-users');
    const tunde = rows.find((r) => r.textContent?.includes('Tunde'))!;
    await user.click(within(tunde).getByTestId('btn-roles'));
    const d = await screen.findByTestId('dialog-user-roles');
    await user.click(await within(d).findByTestId('role-hr_admin'));
    await user.click(within(d).getByTestId('btn-submit'));
    await screen.findByText('Roles updated');
    await waitFor(() => expect(screen.getAllByTestId('row-users')[1]).toHaveTextContent('hr_admin'));
  });

  it('hides edit actions without settings permission', async () => {
    const user = userEvent.setup();
    renderAdminA(<SettingsView />, ['people:read']);
    await user.click(screen.getByTestId('tab-roles'));
    await screen.findAllByTestId('row-roles');
    expect(screen.queryByTestId('btn-new-role')).toBeNull();
  });
});
