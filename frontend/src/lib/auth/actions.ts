import { api } from '@/lib/api';
import {
  authSessionItemSchema,
  loginResponseSchema,
  pageOf,
  platformLoginResponseSchema,
  sessionSchema,
  platformSessionSchema,
  type LoginResponse,
} from '@/lib/schemas';
import { z } from 'zod';

export const authApi = {
  login: (body: { email: string; password: string; tenant?: string }): Promise<LoginResponse> =>
    api.post('/auth/login', body, { schema: loginResponseSchema }),
  verifyMfa: (body: { mfa_token: string; code?: string; recovery_code?: string }) =>
    api.post('/auth/mfa/verify', body, { schema: sessionSchema }),
  logout: () => api.post<void>('/auth/logout'),
  me: () => api.get('/auth/me', { schema: sessionSchema }),
  forgotPassword: (body: { email: string; tenant?: string }) => api.post<void>('/auth/password/forgot', body),
  resetPassword: (body: { token: string; password: string }) => api.post<void>('/auth/password/reset', body),
  changePassword: (body: { current_password: string; new_password: string }) =>
    api.post<void>('/auth/password/change', body),
  enrollMfa: () =>
    api.post('/auth/mfa/enroll', undefined, {
      schema: z.object({ secret: z.string(), otpauth_url: z.string(), qr_svg: z.string().nullish() }),
    }),
  confirmMfa: (body: { code: string }) =>
    api.post('/auth/mfa/confirm', body, {
      schema: z.object({ recovery_codes: z.array(z.string()).default([]) }),
    }),
  sessions: () =>
    api.get('/auth/sessions', {
      schema: z.union([
        pageOf(authSessionItemSchema).transform((p) => p.data),
        z.array(authSessionItemSchema),
      ]),
    }),
  revokeSession: (id: string) => api.delete<void>(`/auth/sessions/${encodeURIComponent(id)}`),
};

export const platformAuthApi = {
  login: (body: { email: string; password: string }) =>
    api.post('/platform/auth/login', body, { schema: platformLoginResponseSchema }),
  verifyMfa: (body: { mfa_token: string; code?: string; recovery_code?: string }) =>
    api.post('/platform/auth/mfa/verify', body, { schema: platformSessionSchema }),
  logout: () => api.post<void>('/platform/auth/logout'),
  me: () => api.get('/platform/auth/me', { schema: platformSessionSchema }),
};
