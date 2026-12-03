import { APIRequestContext, APIResponse, expect, request as pwRequest, test } from '@playwright/test';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { Api, apiLogin } from '../../e2e/support/api';
import { API_URL, PersonaKey, PERSONAS, TENANT_CRAY } from '../../e2e/support/env';

export type Principal = 'anonymous' | 'employee' | 'manager' | 'hr_admin' | 'finance' | 'it_admin' | 'tenant_owner' | 'other_tenant_admin' | 'platform_admin';
export const PRINCIPALS: Principal[] = ['anonymous', 'employee', 'manager', 'hr_admin', 'finance', 'it_admin', 'tenant_owner', 'other_tenant_admin', 'platform_admin'];

const PERSONA_OF: Record<Exclude<Principal, 'anonymous'>, PersonaKey> = {
  employee: 'tunde', manager: 'kwame', hr_admin: 'amina', finance: 'ngozi', it_admin: 'chidi', tenant_owner: 'owner', other_tenant_admin: 'acmeAdmin', platform_admin: 'super',
};

/**
 * Role -> permission table, mirrored from backend/app/core/rbac.go systemRoles() (authoritative at time of writing).
 * Roles listed here are COMPLETE: a permission not in `allow` is asserted as denied. tenant_owner holds every admin permission.
 * If rbac.go changes, override with qa/security/roles.json: { "hr_admin": { "allow": [...] }, ... } (or `"all": true`).
 */
const DEFAULT_ROLES: Record<string, { allow: string[]; all?: boolean }> = {
  hr_admin: { allow: ['settings', 'dashboard:read', 'reports:read', 'people:read', 'people:write', 'people:reveal', 'timeoff:manage', 'benefits:manage', 'recruit:read', 'performance:manage', 'learning:manage', 'surveys:manage', 'lifecycle:manage', 'content:manage', 'audit:read', 'expenses:read'] },
  finance: { allow: ['dashboard:read', 'reports:read', 'payroll:read', 'payroll:approve', 'payroll:pay', 'expenses:read', 'expenses:approve', 'expenses:policy'] },
  it_admin: { allow: ['dashboard:read', 'assets:manage', 'integrations:manage', 'lifecycle:manage'] },
  tenant_owner: { allow: [], all: true },
};
function roleTable(): Record<string, { allow: string[]; all?: boolean }> {
  const f = path.join(__dirname, '..', 'roles.json');
  if (fs.existsSync(f)) return { ...DEFAULT_ROLES, ...JSON.parse(fs.readFileSync(f, 'utf8')) };
  return DEFAULT_ROLES;
}
export function rolePerm(role: string, perm: string): 'allow' | 'deny' | 'unknown' {
  const t = roleTable()[role];
  if (!t) return 'unknown';
  if (t.all || t.allow.includes(perm)) return 'allow';
  return 'deny';
}

export interface Actor {
  name: Principal;
  api: Api;
}

const TOKEN_CACHE = path.join(__dirname, '..', '.cache', 'tokens.json');

/** Logs every principal in once (security/global-setup.ts) and shares the tokens across worker restarts. */
export async function loginAllToCache(): Promise<void> {
  const out: Record<string, { token: string; tenant: string | null }> = {};
  for (const [name, key] of Object.entries(PERSONA_OF) as [Exclude<Principal, 'anonymous'>, PersonaKey][]) {
    const api = await apiLogin(key, await pwRequest.newContext());
    out[name] = { token: api.token!, tenant: name === 'other_tenant_admin' || name === 'platform_admin' ? TENANT_CRAY : api.tenant };
  }
  fs.mkdirSync(path.dirname(TOKEN_CACHE), { recursive: true });
  fs.writeFileSync(TOKEN_CACHE, JSON.stringify(out), { mode: 0o600 });
}

let cache: Promise<Record<Principal, Actor>> | null = null;

export function actors(): Promise<Record<Principal, Actor>> {
  if (!cache) {
    cache = (async () => {
      if (!fs.existsSync(TOKEN_CACHE)) throw new Error('QA: security token cache missing; run through `playwright test -c security/playwright.config.ts` so global-setup can log principals in (is the stack up and seeded?)');
      const saved = JSON.parse(fs.readFileSync(TOKEN_CACHE, 'utf8')) as Record<string, { token: string; tenant: string | null }>;
      const out = {} as Record<Principal, Actor>;
      out.anonymous = { name: 'anonymous', api: new Api(await pwRequest.newContext(), TENANT_CRAY) };
      for (const name of Object.keys(PERSONA_OF) as Exclude<Principal, 'anonymous'>[]) {
        const api = new Api(await pwRequest.newContext(), saved[name].tenant);
        api.token = saved[name].token;
        out[name] = { name, api };
      }
      return out;
    })();
  }
  return cache;
}

export async function actor(p: Principal): Promise<Actor> {
  return (await actors())[p];
}

/** A fresh Idempotency-Key header: money, secret and provisioning routes refuse a request without one (SEC-003). */
export const idem = (): Record<string, string> => ({ 'Idempotency-Key': `qa-${Date.now()}-${Math.random().toString(36).slice(2, 12)}` });

/** Send with bounded retry on 429 (honours Retry-After) so global rate limits do not poison the matrix. */
export async function send(api: Api, method: string, p: string, opts: { data?: unknown; headers?: Record<string, string> } = {}): Promise<APIResponse> {
  let res = await api.call(method, p, { data: method === 'GET' || method === 'DELETE' ? undefined : (opts.data ?? {}), headers: opts.headers });
  for (let i = 0; i < 3 && res.status() === 429; i++) {
    const wait = Math.min(Number(res.headers()['retry-after'] ?? '1') || 1, 5) * 1000;
    await expect.poll(async () => { await new Promise((r) => setTimeout(r, wait)); return true; }, { timeout: wait + 2000 }).toBe(true);
    res = await api.call(method, p, { data: method === 'GET' || method === 'DELETE' ? undefined : (opts.data ?? {}), headers: opts.headers });
  }
  return res;
}

/** Raw request with explicit headers (no automatic Authorization / tenant). */
export async function raw(method: string, p: string, o: { headers?: Record<string, string>; data?: unknown; multipart?: Record<string, any>; ctx?: APIRequestContext; maxRedirects?: number } = {}): Promise<APIResponse> {
  const ctx = o.ctx ?? (await pwRequest.newContext());
  return ctx.fetch(p.startsWith('http') ? p : `${API_URL}${p}`, { method, headers: o.headers, data: o.data as never, multipart: o.multipart, failOnStatusCode: false, maxRedirects: o.maxRedirects ?? 0 });
}

/** Annotate the running test with a severity used by the markdown reporter (Critical|High|Medium|Low|Info). */
export function severity(level: 'Critical' | 'High' | 'Medium' | 'Low' | 'Info', ref?: string) {
  test.info().annotations.push({ type: 'severity', description: level });
  if (ref) test.info().annotations.push({ type: 'ref', description: ref });
}

export const tenantOf = (k: PersonaKey) => PERSONAS[k].tenant;
export const BASE_API = API_URL;
