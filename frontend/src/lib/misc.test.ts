import { describe, expect, it } from 'vitest';
import { cn } from './cn';
import { buildCsp, newNonce } from './csp';
import { ADMIN_NAV, adminActive, adminTitle } from './nav/admin';
import { isActive, titleFor, TAB_BAR } from './nav/employee';
import { loginResponseSchema, oneOf, planSchema, platformTenantSchema, sessionSchema } from './schemas';

describe('cn', () => {
  it('joins truthy values and flattens arrays', () => {
    expect(cn('a', false, null, undefined, 0, ['b', ['c']], 'd')).toBe('a 0 b c d');
    expect(cn()).toBe('');
  });
});

describe('csp', () => {
  it('is strict: nonce scripts, no inline script, no framing, no objects', () => {
    const csp = buildCsp('abc');
    expect(csp).toContain("script-src 'self' 'nonce-abc' 'strict-dynamic'");
    expect(csp).not.toContain("script-src 'self' 'unsafe-inline'");
    expect(csp).not.toMatch(/script-src[^;]*unsafe-eval/);
    expect(csp).toContain("frame-ancestors 'none'");
    expect(csp).toContain("object-src 'none'");
    expect(csp).toContain('upgrade-insecure-requests');
  });
  it('allows eval only in dev and adds the API origin', () => {
    expect(buildCsp('n', { dev: true })).toContain("'unsafe-eval'");
    expect(buildCsp('n', { dev: true })).not.toContain('upgrade-insecure-requests');
    expect(buildCsp('n', { apiOrigin: 'https://api.example.com' })).toContain(
      "connect-src 'self' https://api.example.com",
    );
  });
  it('makes unique nonces', () => {
    expect(newNonce()).not.toBe(newNonce());
    expect(newNonce().length).toBeGreaterThan(16);
  });
});

describe('navigation', () => {
  it('matches active links', () => {
    expect(isActive('/', '/')).toBe(true);
    expect(isActive('/payslips/1', '/payslips')).toBe(true);
    expect(isActive('/payslipsX', '/payslips')).toBe(false);
    expect(titleFor('/time-off')).toBe('Time off');
    expect(titleFor('/nowhere')).toBe('Happy People');
    expect(TAB_BAR.map((t) => t.label)).toEqual(['Home', 'Time off', 'Pay', 'Learn', 'Me']);
  });
  it('admin nav never points at employee routes', () => {
    for (const g of ADMIN_NAV) for (const i of g.items) expect(i.href.startsWith('/admin')).toBe(true);
    expect(adminActive('/admin', '/admin')).toBe(true);
    expect(adminActive('/admin/people', '/admin')).toBe(false);
    expect(adminTitle('/admin/payroll/runs/1')).toBe('Payroll');
    expect(adminTitle('/admin/unknown')).toBe('Admin');
  });
});

describe('schemas', () => {
  const session = {
    user: { id: '1', email: 'a@b.c', name: 'A' },
    permissions: ['people:read'],
    tenant: { id: 't', slug: 'cray', name: 'Cray' },
  };
  it('parses sessions with defaults', () => {
    const s = sessionSchema.parse({ ...session, user: { ...session.user } });
    expect(s.user.roles).toEqual([]);
  });
  it('parses both login outcomes', () => {
    expect(loginResponseSchema.parse({ mfa_required: true, mfa_token: 'x' })).toMatchObject({
      mfa_required: true,
    });
    expect(loginResponseSchema.parse(session)).toHaveProperty('user');
    expect(() => loginResponseSchema.parse({ nonsense: 1 })).toThrow();
  });
  it('accepts bare or wrapped single resources', () => {
    const t = { id: '1', slug: 's', name: 'N', status: 'active', plan: 'p', created_at: '2026-01-01' };
    const schema = oneOf(platformTenantSchema);
    expect(schema.parse(t).limits).toEqual({});
    expect(schema.parse({ data: t }).slug).toBe('s');
    expect(planSchema.parse({ id: '1', code: 'c', name: 'n' }).active).toBe(true);
  });
});
