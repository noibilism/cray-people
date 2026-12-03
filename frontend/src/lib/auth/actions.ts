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

/** `otpauth_uri` is the API name; `otpauth_url` and `qr_svg` are accepted from older mocks. */
export const mfaEnrolSchema = z
  .object({
    secret: z.string(),
    otpauth_uri: z.string().nullish(),
    otpauth_url: z.string().nullish(),
    qr_svg: z.string().nullish(),
  })
  .transform((x) => ({ secret: x.secret, otpauth_uri: x.otpauth_uri ?? x.otpauth_url ?? null, qr_svg: x.qr_svg ?? null }));
export type MfaEnrol = z.infer<typeof mfaEnrolSchema>;
export const mfaConfirmSchema = z.object({ recovery_codes: z.array(z.string()).default([]) });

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
  /** Signed in: no body. During login: pass the step token from the login answer. */
  enrollMfa: (mfaToken?: string) =>
    api.post('/auth/mfa/enroll', mfaToken ? { mfa_token: mfaToken } : undefined, {
      schema: mfaEnrolSchema,
      skipRefresh: true,
    }),
  /** Answers `{recovery_codes[10], ...session}` and, in cookie mode, signs the user in. */
  confirmMfa: (body: { code: string; mfa_token?: string }) =>
    api.post('/auth/mfa/confirm', body, { schema: mfaConfirmSchema, skipRefresh: true }),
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
  enrollMfa: (mfaToken: string) =>
    api.post('/platform/auth/mfa/enroll', { mfa_token: mfaToken }, { schema: mfaEnrolSchema, skipRefresh: true }),
  confirmMfa: (body: { code: string; mfa_token: string }) =>
    api.post('/platform/auth/mfa/confirm', body, { schema: mfaConfirmSchema, skipRefresh: true }),
};
