import { describe, expect, it } from 'vitest';
import { MOCK_MFA_CODE, MOCK_PASSWORD } from '@/mocks/data';
import { setupMockApi } from '@/test/msw';
import { authApi, platformAuthApi } from './actions';

setupMockApi();

describe('authApi (against mock handlers)', () => {
  it('login returns an MFA challenge for admins and a session for employees', async () => {
    const admin = await authApi.login({ email: 'amina.okafor@cray.test', password: MOCK_PASSWORD });
    expect(admin).toMatchObject({ mfa_required: true });
    const emp = await authApi.login({ email: 'tunde.bello@cray.test', password: MOCK_PASSWORD });
    expect('user' in emp && emp.user.name).toBe('Tunde Bello');
  });
  it('rejects wrong credentials with a generic 401', async () => {
    await expect(authApi.login({ email: 'amina.okafor@cray.test', password: 'nope' })).rejects.toMatchObject({
      status: 401,
      code: 'unauthenticated',
    });
  });
  it('verifies MFA codes', async () => {
    const res = await authApi.login({ email: 'amina.okafor@cray.test', password: MOCK_PASSWORD });
    if (!('mfa_token' in res)) throw new Error('expected challenge');
    await expect(authApi.verifyMfa({ mfa_token: res.mfa_token, code: '000000' })).rejects.toMatchObject({
      status: 401,
    });
    const ok = await authApi.verifyMfa({ mfa_token: res.mfa_token, code: MOCK_MFA_CODE });
    expect(ok.permissions).toContain('payroll:read');
  });
  it('lists and revokes sessions, changes and resets passwords', async () => {
    const list = await authApi.sessions();
    expect(list.length).toBeGreaterThan(0);
    await expect(authApi.revokeSession('s-2')).resolves.toBeUndefined();
    await expect(
      authApi.changePassword({ current_password: MOCK_PASSWORD, new_password: 'Another#Pass2026' }),
    ).resolves.toBeUndefined();
    await expect(
      authApi.changePassword({ current_password: 'bad', new_password: 'Another#Pass2026' }),
    ).rejects.toMatchObject({ isValidation: true });
    await expect(authApi.resetPassword({ token: 'expired', password: 'x' })).rejects.toBeDefined();
    await expect(authApi.forgotPassword({ email: 'a@b.c' })).resolves.toBeUndefined();
    await expect(authApi.logout()).resolves.toBeUndefined();
  });
  it('platform login always requires MFA', async () => {
    const r = await platformAuthApi.login({ email: 'super@cray-platform.test', password: MOCK_PASSWORD });
    expect(r).toMatchObject({ mfa_required: true });
    if (!('mfa_token' in r)) throw new Error('expected challenge');
    const s = await platformAuthApi.verifyMfa({ mfa_token: r.mfa_token, code: MOCK_MFA_CODE });
    expect(s.admin.email).toBe('super@cray-platform.test');
    await expect(platformAuthApi.logout()).resolves.toBeUndefined();
  });
});
