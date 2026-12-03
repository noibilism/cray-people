'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Field, Input } from '@/components/ui/Form';
import { api } from '@/lib/api';
import { authApi, platformAuthApi } from '@/lib/auth/actions';
import { clearMfaChallenge, getMfaChallenge, type MfaChallenge } from '@/lib/auth/mfa-challenge';
import { isApiError } from '@/lib/errors';
import { z } from 'zod';

const enrollSchema = z.object({ secret: z.string(), otpauth_url: z.string(), qr_svg: z.string().nullish() });

export function MfaForm({ realm = 'tenant' }: { realm?: 'tenant' | 'platform' }) {
  const router = useRouter();
  const platform = realm === 'platform';
  const loginPath = platform ? '/platform/login' : '/login';
  const [challenge, setChallenge] = useState<MfaChallenge | null>(null);
  const [useRecovery, setUseRecovery] = useState(false);
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [enroll, setEnroll] = useState<z.infer<typeof enrollSchema> | null>(null);
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);

  useEffect(() => {
    const c = getMfaChallenge();
    if (!c || c.realm !== realm) router.replace(loginPath);
    else setChallenge(c);
  }, [realm, router, loginPath]);

  useEffect(() => {
    if (!challenge?.enrollRequired || enroll) return;
    // The MFA token authorises enrollment for this one login only.
    api
      .post(platform ? '/platform/auth/mfa/enroll' : '/auth/mfa/enroll', undefined, {
        schema: enrollSchema,
        headers: { Authorization: `Bearer ${challenge.token}` },
        skipRefresh: true,
      })
      .then(setEnroll)
      .catch(() => setError('Could not start authenticator setup. Go back and sign in again.'));
  }, [challenge, enroll, platform]);

  if (!challenge) return null;

  const finish = () => {
    clearMfaChallenge();
    window.location.assign(challenge.next);
  };

  const verify = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const trimmed = code.replace(/\s/g, '');
      if (challenge.enrollRequired && !recoveryCodes) {
        const res = await api.post<{ recovery_codes?: string[] }>(
          platform ? '/platform/auth/mfa/confirm' : '/auth/mfa/confirm',
          { code: trimmed },
          { headers: { Authorization: `Bearer ${challenge.token}` }, skipRefresh: true },
        );
        setRecoveryCodes(res?.recovery_codes ?? []);
        setCode('');
        return;
      }
      const body = useRecovery
        ? { mfa_token: challenge.token, recovery_code: code.trim() }
        : { mfa_token: challenge.token, code: trimmed };
      await (platform ? platformAuthApi.verifyMfa(body) : authApi.verifyMfa(body));
      finish();
    } catch (err) {
      setCode('');
      if (isApiError(err) && err.status === 429)
        setError('Too many attempts. Wait a few minutes and try again.');
      else if (isApiError(err) && (err.status === 401 || err.status === 400 || err.isValidation))
        setError(
          useRecovery ? 'That recovery code is not valid.' : 'That code is not correct or has expired.',
        );
      else setError('We could not verify the code. Try again.');
    } finally {
      setBusy(false);
    }
  };

  if (recoveryCodes) {
    return (
      <div className="space-y-4">
        <p className="text-sm text-muted">
          Authenticator connected. Save these recovery codes somewhere safe. Each one works once if you lose
          your device.
        </p>
        <ul
          className="grid grid-cols-2 gap-2 rounded-ctl border border-line bg-page p-4 font-mono text-sm font-bold"
          aria-label="Recovery codes"
        >
          {recoveryCodes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
        <Button className="w-full" size="lg" onClick={finish}>
          I saved them, continue
        </Button>
      </div>
    );
  }

  return (
    <form onSubmit={verify} className="space-y-4" noValidate>
      {error ? (
        <div
          role="alert"
          data-testid="form-error"
          className="rounded-ctl border border-[#F5C2C2] bg-bad-bg px-3.5 py-2.5 text-sm font-semibold text-bad"
        >
          {error}
        </div>
      ) : null}
      {challenge.enrollRequired ? (
        <div className="space-y-3 rounded-ctl border border-line bg-page p-4 text-sm">
          <p className="font-bold">Set up your authenticator app</p>
          <p className="text-muted">
            Admin accounts must use two-factor sign in. Add this account in Google Authenticator, 1Password or
            similar, then enter the 6-digit code.
          </p>
          {enroll ? (
            <>
              {enroll.qr_svg ? (
                // eslint-disable-next-line @next/next/no-img-element
                <img
                  alt="QR code for your authenticator app"
                  width={160}
                  height={160}
                  src={`data:image/svg+xml;base64,${enroll.qr_svg}`}
                  className="mx-auto rounded-lg border border-line bg-white p-2"
                />
              ) : null}
              <p className="break-all text-center font-mono text-[13px] font-bold" aria-label="Setup key">
                {enroll.secret}
              </p>
            </>
          ) : (
            <p className="text-muted">Preparing…</p>
          )}
        </div>
      ) : null}
      <Field
        label={useRecovery ? 'Recovery code' : 'Authentication code'}
        hint={
          useRecovery
            ? 'Enter one of your saved recovery codes.'
            : 'Enter the 6-digit code from your authenticator app.'
        }
        required
      >
        <Input
          data-testid="field-mfa-code"
          value={code}
          onChange={(e) => setCode(e.target.value)}
          inputMode={useRecovery ? 'text' : 'numeric'}
          autoComplete="one-time-code"
          autoFocus
          maxLength={useRecovery ? 24 : 7}
          className="text-center text-lg tracking-[0.3em]"
        />
      </Field>
      <Button
        type="submit"
        size="lg"
        className="w-full"
        data-testid="btn-mfa-verify"
        loading={busy}
        disabled={code.replace(/\s/g, '').length < (useRecovery ? 6 : 6)}
      >
        {challenge.enrollRequired && !recoveryCodes ? 'Confirm and continue' : 'Verify'}
      </Button>
      {!challenge.enrollRequired ? (
        <button
          type="button"
          onClick={() => {
            setUseRecovery((v) => !v);
            setCode('');
            setError(null);
          }}
          className="block w-full text-center text-[13px] font-bold text-royal hover:underline"
        >
          {useRecovery ? 'Use authenticator code instead' : 'Use a recovery code'}
        </button>
      ) : null}
    </form>
  );
}
