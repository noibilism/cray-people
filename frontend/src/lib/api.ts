import type { ZodType } from 'zod';
import { API_PREFIX, COOKIES, DEV_TENANT } from '@/lib/config';
import { ApiError } from '@/lib/errors';

export type Realm = 'tenant' | 'platform';
type Query = Record<string, string | number | boolean | null | undefined | (string | number)[]>;

export interface RequestOptions<T = unknown> {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  query?: Query;
  body?: unknown;
  formData?: FormData;
  schema?: ZodType<T>;
  signal?: AbortSignal;
  headers?: Record<string, string>;
  idempotencyKey?: string;
  /** json (default), blob, text, response (raw) */
  responseType?: 'json' | 'blob' | 'text';
  /** Do not try a token refresh on 401 */
  skipRefresh?: boolean;
}

export interface ApiClientConfig {
  /** '' for same origin (default), or an absolute origin on the server */
  baseUrl?: string;
  fetchImpl?: typeof fetch;
  /** Returns the CSRF token for the realm (browser: reads the realm's cookie) */
  getCsrf?: (realm: Realm) => string | undefined;
  /** Called when refresh fails; use to redirect to login */
  onSessionExpired?: (realm: Realm) => void;
  /** Extra headers on every request (server: forwarded Cookie) */
  defaultHeaders?: () => Record<string, string>;
  credentials?: RequestCredentials;
}

const UNSAFE = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);
const NO_REFRESH_PREFIXES = [
  '/auth/login',
  '/auth/refresh',
  '/auth/mfa/verify',
  '/auth/password/',
  '/platform/auth/',
];

export function realmOf(path: string): Realm {
  return path.startsWith('/platform') ? 'platform' : 'tenant';
}

export function readCookie(name: string, source?: string): string | undefined {
  const raw = source ?? (typeof document !== 'undefined' ? document.cookie : '');
  for (const part of raw.split(';')) {
    const idx = part.indexOf('=');
    if (idx < 0) continue;
    if (part.slice(0, idx).trim() === name) return decodeURIComponent(part.slice(idx + 1).trim());
  }
  return undefined;
}

export function buildUrl(base: string, path: string, query?: Query): string {
  const url = `${base.replace(/\/$/, '')}${API_PREFIX}${path.startsWith('/') ? path : `/${path}`}`;
  if (!query) return url;
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === null || v === '') continue;
    if (Array.isArray(v)) v.forEach((x) => sp.append(k, String(x)));
    else sp.set(k, String(v));
  }
  const qs = sp.toString();
  return qs ? `${url}?${qs}` : url;
}

async function toApiError(res: Response): Promise<ApiError> {
  const headerId = res.headers.get('x-request-id') ?? undefined;
  let code =
    res.status === 401
      ? 'unauthenticated'
      : res.status === 403
        ? 'forbidden'
        : res.status === 404
          ? 'not_found'
          : res.status === 429
            ? 'rate_limited'
            : res.status >= 500
              ? 'internal'
              : 'bad_request';
  let message = res.statusText || 'Request failed';
  let details: Record<string, unknown> | undefined;
  let requestId = headerId;
  try {
    const json = (await res.json()) as {
      error?: { code?: string; message?: string; details?: Record<string, unknown>; request_id?: string };
    };
    if (json.error) {
      code = json.error.code ?? code;
      message = json.error.message ?? message;
      details = json.error.details;
      requestId = json.error.request_id ?? requestId;
    }
  } catch {
    /* non-JSON error body */
  }
  return new ApiError({ status: res.status, code, message, details, requestId });
}

export function createApiClient(config: ApiClientConfig = {}) {
  const base = (config.baseUrl ?? '').replace(/\/$/, '');
  const doFetch: typeof fetch = (...args) => (config.fetchImpl ?? fetch)(...args);
  const refreshing: Partial<Record<Realm, Promise<boolean>>> = {};

  function refresh(realm: Realm): Promise<boolean> {
    const existing = refreshing[realm];
    if (existing) return existing;
    const path = realm === 'platform' ? '/platform/auth/refresh' : '/auth/refresh';
    const p = (async () => {
      try {
        const headers: Record<string, string> = { ...(config.defaultHeaders?.() ?? {}) };
        const csrf = config.getCsrf?.(realm);
        if (csrf) headers['X-CSRF-Token'] = csrf;
        const res = await doFetch(buildUrl(base, path), {
          method: 'POST',
          credentials: config.credentials ?? 'include',
          headers,
        });
        return res.ok;
      } catch {
        return false;
      }
    })().finally(() => {
      delete refreshing[realm];
    });
    refreshing[realm] = p;
    return p;
  }

  async function request<T = unknown>(path: string, opts: RequestOptions<T> = {}): Promise<T> {
    const method = opts.method ?? 'GET';
    const realm = realmOf(path);

    const exec = async (): Promise<Response> => {
      const headers: Record<string, string> = {
        Accept: 'application/json',
        ...(config.defaultHeaders?.() ?? {}),
        ...(opts.headers ?? {}),
      };
      let body: BodyInit | undefined;
      if (opts.formData) body = opts.formData;
      else if (opts.body !== undefined) {
        headers['Content-Type'] = 'application/json';
        body = JSON.stringify(opts.body);
      }
      if (UNSAFE.has(method)) {
        const csrf = config.getCsrf?.(realm);
        if (csrf) headers['X-CSRF-Token'] = csrf;
      }
      if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey;
      if (DEV_TENANT && process.env.NODE_ENV !== 'production') headers['X-Tenant'] = DEV_TENANT;
      try {
        return await doFetch(buildUrl(base, path, opts.query), {
          method,
          headers,
          body,
          signal: opts.signal,
          credentials: config.credentials ?? 'include',
          cache: 'no-store',
        });
      } catch (e) {
        if (e instanceof DOMException && e.name === 'AbortError') throw e;
        throw new ApiError({
          status: 0,
          code: 'network',
          message: 'Network error. Check your connection and try again.',
        });
      }
    };

    let res = await exec();
    const canRefresh = !opts.skipRefresh && !NO_REFRESH_PREFIXES.some((p) => path.startsWith(p));
    if (res.status === 401 && canRefresh) {
      const ok = await refresh(realm);
      if (ok) res = await exec();
      else {
        config.onSessionExpired?.(realm);
        throw await toApiError(res);
      }
      if (res.status === 401) config.onSessionExpired?.(realm);
    }
    if (!res.ok) throw await toApiError(res);
    if (res.status === 204) return undefined as T;

    if (opts.responseType === 'blob') return (await res.blob()) as T;
    if (opts.responseType === 'text') return (await res.text()) as T;
    const text = await res.text();
    if (!text) return undefined as T;
    let json: unknown;
    try {
      json = JSON.parse(text);
    } catch {
      throw new ApiError({
        status: 502,
        code: 'invalid_response',
        message: 'The server sent an unreadable response.',
        requestId: res.headers.get('x-request-id') ?? undefined,
      });
    }
    if (opts.schema) {
      const parsed = opts.schema.safeParse(json);
      if (!parsed.success) {
        throw new ApiError({
          status: 502,
          code: 'invalid_response',
          message: 'The server sent an unexpected response.',
          details: {
            issues: parsed.error.issues.slice(0, 5).map((i) => `${i.path.join('.')}: ${i.message}`),
          },
          requestId: res.headers.get('x-request-id') ?? undefined,
        });
      }
      return parsed.data;
    }
    return json as T;
  }

  return {
    request,
    get: <T = unknown>(path: string, opts: Omit<RequestOptions<T>, 'method' | 'body'> = {}) =>
      request<T>(path, { ...opts, method: 'GET' }),
    post: <T = unknown>(
      path: string,
      body?: unknown,
      opts: Omit<RequestOptions<T>, 'method' | 'body'> = {},
    ) => request<T>(path, { ...opts, method: 'POST', body }),
    patch: <T = unknown>(
      path: string,
      body?: unknown,
      opts: Omit<RequestOptions<T>, 'method' | 'body'> = {},
    ) => request<T>(path, { ...opts, method: 'PATCH', body }),
    put: <T = unknown>(path: string, body?: unknown, opts: Omit<RequestOptions<T>, 'method' | 'body'> = {}) =>
      request<T>(path, { ...opts, method: 'PUT', body }),
    delete: <T = unknown>(path: string, opts: Omit<RequestOptions<T>, 'method' | 'body'> = {}) =>
      request<T>(path, { ...opts, method: 'DELETE' }),
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;

export const SESSION_EXPIRED_EVENT = 'cray:session-expired';

/** Browser singleton. Always same origin (`/api/v1`, proxied by Next to API_INTERNAL_URL) so cookies stay first party. */
export const api: ApiClient = createApiClient({
  baseUrl: '',
  getCsrf: (realm) => readCookie(realm === 'platform' ? COOKIES.platformCsrf : COOKIES.csrf),
  onSessionExpired: (realm) => {
    if (typeof window !== 'undefined')
      window.dispatchEvent(new CustomEvent(SESSION_EXPIRED_EVENT, { detail: { realm } }));
  },
});
