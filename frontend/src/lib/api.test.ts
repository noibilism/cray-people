import { describe, expect, it, vi } from 'vitest';
import { z } from 'zod';
import { buildUrl, createApiClient, readCookie, realmOf } from './api';
import { ApiError, errorMessage, isApiError } from './errors';

const json = (body: unknown, init: ResponseInit = {}) =>
  new Response(JSON.stringify(body), { headers: { 'content-type': 'application/json' }, ...init });
const apiErr = (status: number, code: string, extra: Record<string, unknown> = {}) =>
  json({ error: { code, message: `${code} message`, request_id: 'req_1', ...extra } }, { status });

describe('helpers', () => {
  it('reads cookies', () => {
    expect(readCookie('cray_csrf', 'a=1; cray_csrf=tok%20en; b=2')).toBe('tok en');
    expect(readCookie('nope', 'a=1')).toBeUndefined();
  });
  it('builds URLs with query, skipping empties and expanding arrays', () => {
    expect(buildUrl('', '/x', { a: 1, b: '', c: null, d: undefined, e: ['p', 'q'] })).toBe(
      '/api/v1/x?a=1&e=p&e=q',
    );
    expect(buildUrl('https://api.test/', 'y')).toBe('https://api.test/api/v1/y');
  });
  it('picks the realm from the path', () => {
    expect(realmOf('/platform/tenants')).toBe('platform');
    expect(realmOf('/me/profile')).toBe('tenant');
  });
});

describe('api client', () => {
  it('sends credentials, JSON body, CSRF on unsafe methods only and idempotency key', async () => {
    const fetchImpl = vi.fn().mockImplementation(async () => json({ ok: true }));
    const api = createApiClient({ fetchImpl, getCsrf: () => 'csrf1' });
    await api.get('/me/profile');
    await api.post('/me/goals', { a: 1 }, { idempotencyKey: 'k1' });
    const [, get] = fetchImpl.mock.calls[0]!;
    const [url, post] = fetchImpl.mock.calls[1]!;
    expect(get.credentials).toBe('include');
    expect(get.headers['X-CSRF-Token']).toBeUndefined();
    expect(url).toBe('/api/v1/me/goals');
    expect(post.headers['X-CSRF-Token']).toBe('csrf1');
    expect(post.headers['Idempotency-Key']).toBe('k1');
    expect(post.headers['Content-Type']).toBe('application/json');
    expect(post.body).toBe('{"a":1}');
  });

  it('maps the contract error envelope to ApiError with request id', async () => {
    const api = createApiClient({
      fetchImpl: vi
        .fn()
        .mockImplementation(async () =>
          apiErr(422, 'validation_failed', { details: { fields: { email: 'invalid' } } }),
        ),
    });
    const e = (await api.get('/x').catch((x) => x)) as ApiError;
    expect(isApiError(e)).toBe(true);
    expect(e.code).toBe('validation_failed');
    expect(e.requestId).toBe('req_1');
    expect(e.isValidation).toBe(true);
    expect(e.fieldErrors).toEqual({ email: 'invalid' });
    expect(e.display).toBe('validation_failed message: invalid (ref req_1)');
    expect(errorMessage(e)).toContain('ref req_1');
  });

  it('falls back to status mapping and the x-request-id header for non-JSON errors', async () => {
    const res = new Response('<html>bad gateway</html>', {
      status: 503,
      headers: { 'x-request-id': 'hdr9' },
    });
    const api = createApiClient({ fetchImpl: vi.fn().mockImplementation(async () => res.clone()) });
    const e = (await api.get('/x').catch((x) => x)) as ApiError;
    expect(e).toBeInstanceOf(ApiError);
    expect(e.code).toBe('internal');
    expect(e.requestId).toBe('hdr9');
  });

  it('turns network failures into a network ApiError', async () => {
    const api = createApiClient({ fetchImpl: vi.fn().mockRejectedValue(new TypeError('fetch failed')) });
    const e = (await api.get('/x').catch((x) => x)) as ApiError;
    expect(e.code).toBe('network');
    expect(e.status).toBe(0);
  });

  it('refreshes once on 401 and retries the original request', async () => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(apiErr(401, 'unauthenticated'))
      .mockResolvedValueOnce(new Response(null, { status: 204 })) // refresh
      .mockResolvedValueOnce(json({ name: 'Ada' }));
    const onSessionExpired = vi.fn();
    const api = createApiClient({ fetchImpl, onSessionExpired });
    await expect(api.get('/me/profile')).resolves.toEqual({ name: 'Ada' });
    expect(fetchImpl.mock.calls[1]![0]).toBe('/api/v1/auth/refresh');
    expect(fetchImpl.mock.calls[1]![1].method).toBe('POST');
    expect(onSessionExpired).not.toHaveBeenCalled();
  });

  it('shares a single refresh between concurrent 401s', async () => {
    let refreshes = 0;
    const fetchImpl = vi.fn(async (url: string, init: RequestInit) => {
      if (url.endsWith('/auth/refresh')) {
        refreshes++;
        await new Promise((r) => setTimeout(r, 10));
        return new Response(null, { status: 204 });
      }
      const retry = (init.headers as Record<string, string>)['x-retry'];
      void retry;
      // first call per path fails, second succeeds
      const seen = (fetchImpl.mock.calls as unknown[][]).filter((c) => c[0] === url).length;
      return seen === 1 ? apiErr(401, 'unauthenticated') : json({ url });
    });
    const api = createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const results = await Promise.all([api.get('/a'), api.get('/b'), api.get('/c')]);
    expect(results).toHaveLength(3);
    expect(refreshes).toBe(1);
  });

  it('signals session expiry and throws when refresh fails', async () => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(apiErr(401, 'unauthenticated'))
      .mockResolvedValueOnce(apiErr(401, 'unauthenticated'));
    const onSessionExpired = vi.fn();
    const api = createApiClient({ fetchImpl, onSessionExpired });
    const e = (await api.get('/me/profile').catch((x) => x)) as ApiError;
    expect(e.status).toBe(401);
    expect(onSessionExpired).toHaveBeenCalledWith('tenant');
  });

  it('does not refresh for login or platform auth calls, and uses the platform refresh for platform paths', async () => {
    const f1 = vi.fn().mockImplementation(async () => apiErr(401, 'unauthenticated'));
    const a1 = createApiClient({ fetchImpl: f1 });
    await a1.post('/auth/login', {}).catch(() => undefined);
    expect(f1).toHaveBeenCalledTimes(1);

    const f2 = vi
      .fn()
      .mockResolvedValueOnce(apiErr(401, 'unauthenticated'))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(json({ data: [] }));
    const a2 = createApiClient({ fetchImpl: f2 });
    await a2.get('/platform/tenants');
    expect(f2.mock.calls[1]![0]).toBe('/api/v1/platform/auth/refresh');
  });

  it('validates responses with zod and reports invalid_response', async () => {
    const api = createApiClient({ fetchImpl: vi.fn().mockImplementation(async () => json({ id: 5 })) });
    const e = (await api.get('/x', { schema: z.object({ id: z.string() }) }).catch((x) => x)) as ApiError;
    expect(e.code).toBe('invalid_response');
    expect((e.details.issues as string[])[0]).toContain('id');
    const ok = createApiClient({ fetchImpl: vi.fn().mockImplementation(async () => json({ id: 'a' })) });
    await expect(ok.get('/x', { schema: z.object({ id: z.string() }) })).resolves.toEqual({ id: 'a' });
  });

  it('handles 204, empty body, text, blob and unreadable JSON', async () => {
    const api = createApiClient({
      fetchImpl: vi
        .fn()
        .mockResolvedValueOnce(new Response(null, { status: 204 }))
        .mockResolvedValueOnce(new Response('', { status: 200 }))
        .mockResolvedValueOnce(new Response('hello'))
        .mockResolvedValueOnce(new Response('bytes'))
        .mockResolvedValueOnce(new Response('{oops')),
    });
    expect(await api.delete('/x')).toBeUndefined();
    expect(await api.get('/x')).toBeUndefined();
    expect(await api.get('/x', { responseType: 'text' })).toBe('hello');
    expect((await api.get<Blob>('/x', { responseType: 'blob' })).size).toBe(5);
    const e = (await api.get('/x').catch((x) => x)) as ApiError;
    expect(e.code).toBe('invalid_response');
  });

  it('sends multipart bodies without a JSON content type', async () => {
    const fetchImpl = vi.fn().mockImplementation(async () => json({}));
    const api = createApiClient({ fetchImpl });
    const fd = new FormData();
    fd.append('file', new Blob(['x']), 'a.txt');
    await api.post('/me/documents', undefined, { formData: fd });
    const init = fetchImpl.mock.calls[0]![1];
    expect(init.body).toBe(fd);
    expect(init.headers['Content-Type']).toBeUndefined();
  });

  it('supports patch and put helpers', async () => {
    const fetchImpl = vi.fn().mockImplementation(async () => json({}));
    const api = createApiClient({ fetchImpl });
    await api.patch('/x', { a: 1 });
    await api.put('/x', { a: 1 });
    expect(fetchImpl.mock.calls.map((c) => c[1].method)).toEqual(['PATCH', 'PUT']);
  });
});

describe('ApiError', () => {
  it('derives flags and field errors', () => {
    const e = new ApiError({
      status: 403,
      code: 'forbidden',
      message: 'no',
      details: { email: ['bad', 'worse'], n: 3 },
    });
    expect(e.isForbidden).toBe(true);
    expect(e.isUnauthenticated).toBe(false);
    expect(e.fieldErrors).toEqual({ email: 'bad' });
    expect(e.display).toBe('no');
    expect(errorMessage(new Error('plain'))).toBe('plain');
    expect(errorMessage(42)).toBe('Something went wrong. Try again.');
  });
});
