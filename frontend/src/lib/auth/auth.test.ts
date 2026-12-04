import { describe, expect, it } from 'vitest';
import { areaOf, decideAccess, safeNext } from './guards';
import { clearMfaChallenge, getMfaChallenge, setMfaChallenge } from './mfa-challenge';
import { checkPassword } from './password';
import { can, canAll, canAny, hasAdminPermission } from './permissions';

describe('permissions', () => {
  it('matches exact, module wildcard and global wildcard', () => {
    expect(can(['payroll:read'], 'payroll:read')).toBe(true);
    expect(can(['payroll:read'], 'payroll:approve')).toBe(false);
    expect(can(['payroll:*'], 'payroll:approve')).toBe(true);
    expect(can(['*'], 'anything:goes')).toBe(true);
    expect(can([], 'payroll:read')).toBe(false);
    expect(can(null, 'payroll:read')).toBe(false);
  });
  it('supports any and all', () => {
    expect(canAny(['a:b'], ['x:y', 'a:b'])).toBe(true);
    expect(canAll(['a:b'], ['x:y', 'a:b'])).toBe(false);
    expect(canAll(['a:b', 'x:y'], ['x:y', 'a:b'])).toBe(true);
  });
  it('detects admin users', () => {
    expect(hasAdminPermission([])).toBe(false);
    expect(hasAdminPermission(undefined)).toBe(false);
    expect(hasAdminPermission(['self:read', 'me:profile'])).toBe(false);
    expect(hasAdminPermission(['self:read', 'people:read'])).toBe(true);
  });
});

describe('route guards', () => {
  const none = { hasSession: false, hasPlatformSession: false };
  it('classifies routes', () => {
    expect(areaOf('/')).toBe('employee');
    expect(areaOf('/payslips')).toBe('employee');
    expect(areaOf('/admin')).toBe('admin');
    expect(areaOf('/admin/people/1')).toBe('admin');
    expect(areaOf('/administrators')).toBe('employee');
    expect(areaOf('/platform/tenants')).toBe('platform');
    expect(areaOf('/platform/login')).toBe('public');
    expect(areaOf('/platform/login/mfa')).toBe('public');
    expect(areaOf('/login')).toBe('public');
    expect(areaOf('/careers/123')).toBe('public');
    expect(areaOf('/manifest.webmanifest')).toBe('public');
  });
  it('redirects unauthenticated users to login with next', () => {
    expect(decideAccess({ pathname: '/payslips', search: '?y=1', ...none })).toEqual({
      action: 'redirect',
      to: '/login?next=%2Fpayslips%3Fy%3D1',
    });
    expect(decideAccess({ pathname: '/admin', ...none })).toEqual({
      action: 'redirect',
      to: '/login?next=%2Fadmin',
    });
  });
  it('allows public routes', () => {
    expect(decideAccess({ pathname: '/careers', ...none }).action).toBe('allow');
    expect(decideAccess({ pathname: '/login', ...none }).action).toBe('allow');
  });
  it('sends already signed-in users away from login once the session is loaded', () => {
    expect(
      decideAccess({ pathname: '/login', hasSession: true, hasPlatformSession: false, permissions: [] }),
    ).toEqual({ action: 'redirect', to: '/' });
    expect(decideAccess({ pathname: '/login', hasSession: true, hasPlatformSession: false }).action).toBe(
      'allow',
    );
  });
  it('forbids admin routes without an admin permission', () => {
    expect(
      decideAccess({
        pathname: '/admin/payroll',
        hasSession: true,
        hasPlatformSession: false,
        permissions: [],
      }),
    ).toEqual({ action: 'forbidden' });
    expect(
      decideAccess({
        pathname: '/admin/payroll',
        hasSession: true,
        hasPlatformSession: false,
        permissions: ['payroll:read'],
      }).action,
    ).toBe('allow');
    // middleware does not know permissions: it lets the layout decide
    expect(
      decideAccess({ pathname: '/admin/payroll', hasSession: true, hasPlatformSession: false }).action,
    ).toBe('allow');
  });
  it('requires a platform session for platform routes, and a tenant session does not count', () => {
    expect(
      decideAccess({ pathname: '/platform/tenants', hasSession: true, hasPlatformSession: false }).action,
    ).toBe('redirect');
    expect(
      decideAccess({ pathname: '/platform/tenants', hasSession: false, hasPlatformSession: true }).action,
    ).toBe('allow');
    expect(
      decideAccess({ pathname: '/platform/login', hasSession: false, hasPlatformSession: true }),
    ).toEqual({ action: 'redirect', to: '/platform/tenants' });
  });
  it('refuses open redirects', () => {
    expect(safeNext('/admin')).toBe('/admin');
    expect(safeNext('https://evil.test')).toBe('/');
    expect(safeNext('//evil.test')).toBe('/');
    expect(safeNext('/\\evil.test')).toBe('/');
    // SEC2-008: whitespace that URL parsers strip turns "/<tab>/host" into "//host"
    for (const bad of ['/\t/evil.test', '/\n/evil.test', '/\r/evil.test', '/ /evil.test', '/\u0000/evil.test', '/a\\evil.test', '///evil.test', 'javascript:alert(1)']) {
      expect(safeNext(bad), JSON.stringify(bad)).toBe('/');
    }
    expect(safeNext('/admin/people?status=active&q=a%20b#x')).toBe('/admin/people?status=active&q=a%20b#x');
    expect(safeNext('/session/refresh?next=%2Fadmin')).toBe('/session/refresh?next=%2Fadmin');
    expect(safeNext(null, '/x')).toBe('/x');
  });
});

describe('mfa challenge', () => {
  it('lives in memory and expires', () => {
    setMfaChallenge({ token: 't', realm: 'tenant', enrollRequired: false, next: '/' });
    expect(getMfaChallenge()?.token).toBe('t');
    expect(getMfaChallenge(Date.now() + 6 * 60_000)).toBeNull();
    setMfaChallenge({ token: 't2', realm: 'platform', enrollRequired: true, next: '/p' });
    clearMfaChallenge();
    expect(getMfaChallenge()).toBeNull();
  });
});

describe('password policy', () => {
  it('lists what is missing', () => {
    expect(checkPassword('short').ok).toBe(false);
    expect(checkPassword('alllowercaseletters').problems).toContain('Upper and lower case letters');
    expect(checkPassword('CrayPeople#2026').ok).toBe(true);
    expect(checkPassword('CrayPeopleNoDigits#').problems).toEqual(['A number']);
  });
});
