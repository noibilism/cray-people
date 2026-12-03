import { APIRequestContext, APIResponse, expect, request as pwRequest } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { API_URL, PERSONAS, PersonaKey, demoPassword, REPO_ROOT } from './env';
import { freshCode } from './totp';

export interface ApiOpts {
  headers?: Record<string, string>;
  data?: unknown;
  multipart?: Record<string, string | number | boolean | { name: string; mimeType: string; buffer: Buffer }>;
  params?: Record<string, string | number | boolean>;
  failOnStatusCode?: boolean;
}

/** Thin authenticated client for setup/teardown/assertions via the real HTTP API. */
export class Api {
  token: string | null = null;
  constructor(public ctx: APIRequestContext, public tenant: string | null) {}

  private headers(extra: Record<string, string> = {}): Record<string, string> {
    const h: Record<string, string> = { ...extra };
    if (this.token) h.Authorization = `Bearer ${this.token}`;
    if (this.tenant) h['X-Tenant'] = this.tenant;
    return h;
  }

  async call(method: string, path: string, o: ApiOpts = {}): Promise<APIResponse> {
    const headers = this.headers(o.headers);
    // Like the web client, send a fresh Idempotency-Key with every mutation: payroll pay/approve/reverse, expense batch
    // pay, integration secrets and offboarding refuse a request without one (SEC-003). Pass `'Idempotency-Key': ''` to send none.
    if (method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS' && !('Idempotency-Key' in headers)) {
      headers['Idempotency-Key'] = `qa-${Date.now()}-${Math.random().toString(36).slice(2, 12)}`;
    }
    return this.ctx.fetch(`${API_URL}${path}`, {
      method,
      headers,
      data: o.data as never,
      multipart: o.multipart as never,
      params: o.params,
      failOnStatusCode: o.failOnStatusCode ?? false,
    });
  }
  get = (p: string, o?: ApiOpts) => this.call('GET', p, o);
  post = (p: string, data?: unknown, o: ApiOpts = {}) => this.call('POST', p, { ...o, data });
  patch = (p: string, data?: unknown, o: ApiOpts = {}) => this.call('PATCH', p, { ...o, data });
  del = (p: string, o?: ApiOpts) => this.call('DELETE', p, o);

  /** GET and return `.data` of the standard envelope; fails the test on non-2xx. */
  async list<T = Record<string, unknown>>(path: string, params?: Record<string, string | number | boolean>): Promise<T[]> {
    const r = await this.get(path, { params });
    expect(r.ok(), `GET ${path} -> ${r.status()}`).toBeTruthy();
    const body = await r.json();
    return (body.data ?? body) as T[];
  }
  async json<T = Record<string, any>>(r: APIResponse): Promise<T> {
    return (await r.json()) as T;
  }
  /** POST that must succeed; returns parsed body (`data` unwrapped when present). */
  async create<T = Record<string, any>>(path: string, data: unknown, o: ApiOpts = {}): Promise<T> {
    const r = await this.post(path, data, o);
    expect(r.ok(), `POST ${path} -> ${r.status()} ${await r.text()}`).toBeTruthy();
    const body = await r.json();
    return (body.data ?? body) as T;
  }
}

/** Log a persona in over the API (Bearer mode), handling MFA with the fixed dev secret. */
export async function apiLogin(key: PersonaKey, ctx?: APIRequestContext): Promise<Api> {
  const p = PERSONAS[key];
  const c = ctx ?? (await pwRequest.newContext());
  const api = new Api(c, p.tenant);
  const loginPath = p.realm === 'platform' ? '/platform/auth/login' : '/auth/login';
  const body: Record<string, unknown> = { email: p.email, password: demoPassword(), token_delivery: 'body' };
  if (p.tenant) body.tenant = p.tenant;
  const res = await api.post(loginPath, body);
  expect(res.ok(), `login ${p.email} -> ${res.status()} ${await res.text()}`).toBeTruthy();
  let json = await res.json();
  let data = json.data ?? json;
  if (data.mfa_required) {
    const verifyPath = p.realm === 'platform' ? '/platform/auth/mfa/verify' : '/auth/mfa/verify';
    // A replayed code inside the same TOTP step is rejected; freshCode() waits for rollover without sleeping.
    const v = await api.post(verifyPath, { mfa_token: data.mfa_token, code: await freshCode(p.email), token_delivery: 'body' });
    expect(v.ok(), `mfa ${p.email} -> ${v.status()} ${await v.text()}`).toBeTruthy();
    json = await v.json();
    data = json.data ?? json;
  }
  api.token = data.access_token ?? data.token ?? null;
  expect(api.token, `no access_token in login response for ${p.email} (API contract says Bearer is supported for tests)`).toBeTruthy();
  return api;
}

/** Anonymous client for a tenant (public careers, negative tests). */
export async function anonApi(tenant: string | null = null): Promise<Api> {
  return new Api(await pwRequest.newContext(), tenant);
}

/**
 * Reset the database to the deterministic seed. Set QA_RESET_CMD (run from repo root through bash),
 * e.g. `cd backend && go run . artisan migrate:fresh --seed`. Without it, this is a no-op and tests rely on
 * unique-named data (all specs are written to be independent of reset).
 */
export function resetAndSeed(): void {
  const cmd = process.env.QA_RESET_CMD;
  if (!cmd) return;
  execFileSync('bash', ['-lc', cmd], { cwd: REPO_ROOT, stdio: 'inherit', env: { ...process.env, SEED: 'true' } });
}
