import { APIRequestContext, APIResponse, expect, request as pwRequest } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { API_URL, PERSONAS, PersonaKey, demoPassword, REPO_ROOT } from './env';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { freshCode } from './totp';
import { withLock } from './lock';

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
    let v = await api.post(verifyPath, { mfa_token: data.mfa_token, code: await freshCode(p.email), token_delivery: 'body' });
    if (v.status() === 401 || v.status() === 422) {
      // The server remembers the last TOTP step it accepted (also from a previous run or an earlier API/UI login that this
      // process did not make). Replay protection stays on: wait for the next step and verify once more with a new code.
      v = await api.post(verifyPath, { mfa_token: data.mfa_token, code: await freshCode(p.email), token_delivery: 'body' });
    }
    expect(v.ok(), `mfa ${p.email} -> ${v.status()} ${await v.text()}`).toBeTruthy();
    json = await v.json();
    data = json.data ?? json;
  }
  api.token = data.access_token ?? data.token ?? null;
  expect(api.token, `no access_token in login response for ${p.email} (API contract says Bearer is supported for tests)`).toBeTruthy();
  return api;
}

const TOKEN_TTL_MS = 8 * 60_000; // access tokens live 15 min

/**
 * API login for a persona, reusing a still-valid access token cached per project run. A cached token is checked against
 * the session endpoint and replaced by a real login when it was revoked (logout / revoke-session tests) or is old.
 * This keeps the login endpoints, with their per-IP and per-account throttles, at about one call per persona per project.
 */
export async function cachedApiLogin(key: PersonaKey, dir: string, ctx?: APIRequestContext): Promise<Api> {
  const p = PERSONAS[key];
  const file = path.join(dir, `api-${key}.json`);
  const c = ctx ?? (await pwRequest.newContext());
  const meHeaders = (token: string): Record<string, string> => ({ Authorization: `Bearer ${token}`, ...(p.tenant ? { 'X-Tenant': p.tenant } : {}) });
  const meUrl = `${API_URL}${p.realm === 'platform' ? '/platform/auth/me' : '/auth/me'}`;
  const fromCache = async (): Promise<Api | null> => {
    try {
      const c0 = JSON.parse(fs.readFileSync(file, 'utf8')) as { token: string; at: number };
      if (Date.now() - c0.at > TOKEN_TTL_MS) return null;
      const r = await c.fetch(meUrl, { headers: meHeaders(c0.token), failOnStatusCode: false });
      if (!r.ok()) return null;
      const api = new Api(c, p.tenant);
      api.token = c0.token;
      return api;
    } catch {
      return null;
    }
  };
  const hit = await fromCache();
  if (hit) return hit;
  return withLock(`apitoken-${path.basename(path.dirname(file))}-${key}`, async () => {
    const again = await fromCache();
    if (again) return again;
    const api = await apiLogin(key, c);
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(file, JSON.stringify({ token: api.token, at: Date.now() }));
    return api;
  });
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
