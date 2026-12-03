'use client';

import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Field, Input } from '@/components/ui/Form';
import { authApi, platformAuthApi } from '@/lib/auth/actions';
import { safeNext } from '@/lib/auth/guards';
import { setMfaChallenge } from '@/lib/auth/mfa-challenge';
import { api, readCookie } from '@/lib/api';
import { COOKIES, DEV_TENANT } from '@/lib/config';
import { isApiError } from '@/lib/errors';

export function LoginForm({ realm = 'tenant' }: { realm?: 'tenant' | 'platform' }) {
  const router = useRouter();
  const params = useSearchParams();
  const platform = realm === 'platform';
  const next = safeNext(params.get('next'), platform ? '/platform/tenants' : '/');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [tenant, setTenant] = useState(DEV_TENANT);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // The refresh cookie is scoped to /api/v1/auth, so server navigations cannot see it: after the 15 minute access
  // token lapses they land here. A readable CSRF cookie means a session existed, so try one silent refresh.
  useEffect(() => {
    if (!readCookie(platform ? COOKIES.platformCsrf : COOKIES.csrf)) return;
    if (readCookie('cray_sr')) return; // we just tried: do not loop
    let alive = true;
    api
      .post(platform ? '/platform/auth/refresh' : '/auth/refresh', undefined, { skipRefresh: true })
      .then(() => {
        if (!alive) return;
        document.cookie = 'cray_sr=1; Max-Age=15; Path=/; SameSite=Lax';
        window.location.assign(next);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [platform, next]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const res = platform
        ? await platformAuthApi.login({ email: email.trim(), password })
        : await authApi.login({ email: email.trim(), password, tenant: tenant.trim() || undefined });
      if (res.mfa_required) {
        setMfaChallenge({
          token: res.mfa_token,
          realm,
          enrollRequired: Boolean(res.mfa_enroll_required),
          next,
        });
        router.push(platform ? '/platform/login/mfa' : '/mfa');
        return;
      }
      window.location.assign(next); // full navigation so server components see the new cookies
    } catch (err) {
      if (isApiError(err) && err.status === 429)
        setError('Too many attempts. Wait a few minutes and try again.');
      else if (isApiError(err) && err.status === 401) setError('Email or password is incorrect.');
      else if (isApiError(err) && err.code === 'network') setError(err.message);
      else setError('We could not sign you in. Try again.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4" noValidate>
      {error ? (
        <div
          role="alert"
          data-testid="form-error"
          className="rounded-ctl border border-[#F5C2C2] bg-bad-bg px-3.5 py-2.5 text-sm font-semibold text-bad"
        >
          {error}
        </div>
      ) : null}
      {!platform ? (
        <Field
          label="Workspace"
          hint="Your company workspace, for example cray. Leave blank if you opened your company address."
        >
          <Input
            data-testid="field-tenant"
            value={tenant}
            onChange={(e) => setTenant(e.target.value)}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            placeholder="cray"
          />
        </Field>
      ) : null}
      <Field label="Work email" required>
        <Input
          data-testid="field-email"
          type="email"
          autoComplete="username"
          required
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          placeholder="you@company.com"
        />
      </Field>
      <Field label="Password" required>
        <Input
          data-testid="field-password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
      </Field>
      {!platform ? (
        <div className="text-right text-[13px]">
          <Link href="/forgot-password" className="font-bold text-royal hover:underline">
            Forgot password?
          </Link>
        </div>
      ) : null}
      <Button
        type="submit"
        size="lg"
        className="w-full"
        loading={busy}
        disabled={!email || !password}
        data-testid="btn-login"
      >
        Sign in
      </Button>
    </form>
  );
}
