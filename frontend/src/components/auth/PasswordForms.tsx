'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Field, Input } from '@/components/ui/Form';
import { useToast } from '@/components/ui/Toast';
import { authApi } from '@/lib/auth/actions';
import { checkPassword } from '@/lib/auth/password';
import { DEV_TENANT } from '@/lib/config';
import { errorMessage, isApiError } from '@/lib/errors';

function Rules({ password }: { password: string }) {
  const { problems } = checkPassword(password);
  if (!password)
    return (
      <p className="text-xs text-muted">
        Use 12 or more characters with upper and lower case letters, a number and a symbol.
      </p>
    );
  return problems.length === 0 ? (
    <p className="text-xs font-semibold text-good">Strong enough.</p>
  ) : (
    <p className="text-xs font-semibold text-bad">Still needed: {problems.join(', ').toLowerCase()}.</p>
  );
}

export function ForgotPasswordForm() {
  const [email, setEmail] = useState('');
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await authApi.forgotPassword({ email: email.trim(), tenant: DEV_TENANT || undefined });
      setDone(true);
    } catch (err) {
      if (isApiError(err) && err.status === 429) setError('Too many requests. Try again in a few minutes.');
      else setDone(true); // never reveal whether an account exists
    } finally {
      setBusy(false);
    }
  };

  if (done)
    return (
      <div role="status" className="space-y-4 text-sm">
        <p data-testid="form-success" className="rounded-ctl bg-good-bg px-3.5 py-3 font-semibold text-good">
          If an account exists for {email}, a reset link is on its way. It expires in 30 minutes.
        </p>
        <Link href="/login" className="font-bold text-royal hover:underline">
          Back to sign in
        </Link>
      </div>
    );
  return (
    <form onSubmit={submit} className="space-y-4">
      {error ? (
        <p role="alert" className="text-sm font-semibold text-bad">
          {error}
        </p>
      ) : null}
      <Field name="email" label="Work email" required>
        <Input
          type="email"
          autoComplete="username"
          required
          value={email}
          onChange={(e) => setEmail(e.target.value)}
        />
      </Field>
      <Button
        type="submit"
        size="lg"
        className="w-full"
        loading={busy}
        disabled={!email}
        data-testid="btn-submit"
      >
        Send reset link
      </Button>
    </form>
  );
}

export function ResetPasswordForm({ invite = false }: { invite?: boolean } = {}) {
  const params = useSearchParams();
  const token = params.get('token') ?? '';
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  const mismatch = confirm.length > 0 && confirm !== password;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await authApi.resetPassword({ token, password });
      setDone(true);
    } catch (err) {
      setError(
        isApiError(err) && err.isValidation
          ? err.fieldErrors.password
            ? `Password ${err.fieldErrors.password}`
            : err.message
          : invite
            ? 'This invitation is invalid, already used or has expired. Ask your administrator for a new one.'
            : 'This link is invalid or has expired. Request a new one.',
      );
    } finally {
      setBusy(false);
    }
  };

  if (!token)
    return (
      <p role="alert" className="text-sm font-semibold text-bad">
        {invite
          ? 'This invitation link is missing its token. Ask your administrator for a new one.'
          : 'This reset link is missing its token. Request a new link.'}
      </p>
    );
  if (done)
    return (
      <div role="status" className="space-y-4 text-sm">
        <p data-testid="form-success" className="rounded-ctl bg-good-bg px-3.5 py-3 font-semibold text-good">
          {invite
            ? 'Your password is set. Sign in to finish setting up your account; you may be asked to set up two-step verification.'
            : 'Password updated. You can sign in now.'}
        </p>
        <Link
          href="/login"
          className="inline-flex h-12 w-full items-center justify-center rounded-ctl bg-navy font-bold text-white"
        >
          Sign in
        </Link>
      </div>
    );
  return (
    <form onSubmit={submit} className="space-y-4">
      {error ? (
        <p role="alert" className="text-sm font-semibold text-bad">
          {error}
        </p>
      ) : null}
      <Field name="password" label={invite ? 'Choose a password' : 'New password'} required>
        <Input
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
      </Field>
      <Rules password={password} />
      <Field
        name="password_confirm"
        label="Confirm new password"
        error={mismatch ? 'Passwords do not match' : null}
        required
      >
        <Input
          type="password"
          autoComplete="new-password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          required
        />
      </Field>
      <Button
        type="submit"
        size="lg"
        className="w-full"
        loading={busy}
        disabled={!checkPassword(password).ok || password !== confirm}
        data-testid="btn-submit"
      >
        {invite ? 'Set password and continue' : 'Set new password'}
      </Button>
    </form>
  );
}

export function ChangePasswordForm() {
  const toast = useToast();
  const [current, setCurrent] = useState('');
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  const mismatch = confirm.length > 0 && confirm !== password;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await authApi.changePassword({ current_password: current, new_password: password });
      toast.success('Password changed', 'Other devices were signed out.');
      setDone(true);
      setCurrent('');
      setPassword('');
      setConfirm('');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="max-w-md space-y-4">
      {done ? (
        <p
          data-testid="form-success"
          role="status"
          className="rounded-ctl bg-good-bg px-3.5 py-3 text-sm font-semibold text-good"
        >
          Password changed. Other devices were signed out.
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm font-semibold text-bad">
          {error}
        </p>
      ) : null}
      <Field name="current_password" label="Current password" required>
        <Input
          type="password"
          autoComplete="current-password"
          value={current}
          onChange={(e) => setCurrent(e.target.value)}
          required
        />
      </Field>
      <Field name="new_password" label="New password" required>
        <Input
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
      </Field>
      <Rules password={password} />
      <Field
        name="password_confirm"
        label="Confirm new password"
        error={mismatch ? 'Passwords do not match' : null}
        required
      >
        <Input
          type="password"
          autoComplete="new-password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          required
        />
      </Field>
      <Button
        type="submit"
        loading={busy}
        disabled={!current || !checkPassword(password).ok || password !== confirm}
        data-testid="btn-submit"
      >
        Change password
      </Button>
    </form>
  );
}
