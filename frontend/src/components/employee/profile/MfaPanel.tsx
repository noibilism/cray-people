'use client';

import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Field, Input } from '@/components/ui/Form';
import { Panel } from '@/components/ui/Card';
import { useToast } from '@/components/ui/Toast';
import { QrCode } from '@/components/auth/QrCode';
import { authApi, type MfaEnrol } from '@/lib/auth/actions';
import { useSession } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';

/** Two-factor sign in: start enrolment, confirm with a code, then save the recovery codes. */
export function MfaPanel() {
  const toast = useToast();
  const { session, refresh } = useSession();
  const enabled = session?.user.mfa_enabled === true;
  const [enrol, setEnrol] = useState<MfaEnrol | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const start = async () => {
    setBusy(true);
    setError(null);
    try {
      setEnrol(await authApi.enrollMfa());
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const confirm = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const res = await authApi.confirmMfa({ code: code.replace(/\s/g, '') });
      setCodes(res.recovery_codes);
      setEnrol(null);
      setCode('');
      toast.success('Two-factor sign in is on');
      void refresh();
    } catch (err) {
      setError(errorMessage(err, 'That code did not work. Check your app and try again.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Panel
      title="Two-factor sign in"
      description="Add a code from an authenticator app to protect your account."
      actions={<Chip kind={enabled || codes ? 'good' : 'neutral'}>{enabled || codes ? 'On' : 'Off'}</Chip>}
    >
      <div data-testid="mfa-panel" className="space-y-4">
        {error ? (
          <div
            role="alert"
            data-testid="form-error"
            className="rounded-ctl border border-[#F5C2C2] bg-bad-bg px-3.5 py-2.5 text-sm font-semibold text-bad"
          >
            {error}
          </div>
        ) : null}
        {codes ? (
          <div className="space-y-3 rounded-ctl border border-line bg-page p-4">
            <p className="text-sm font-bold">Save your recovery codes</p>
            <p className="text-[13px] text-muted">
              Each code works once if you lose your phone. They will not be shown again.
            </p>
            <ul
              data-testid="recovery-codes"
              className="grid grid-cols-2 gap-1.5 font-mono text-[13px] font-bold"
            >
              {codes.map((c) => (
                <li key={c}>{c}</li>
              ))}
            </ul>
            <Button variant="outline" onClick={() => setCodes(null)}>
              I saved them
            </Button>
          </div>
        ) : enrol ? (
          <form onSubmit={confirm} className="space-y-3" noValidate>
            <p className="text-sm text-muted">
              Add this account in Google Authenticator, 1Password or a similar app, then enter the 6-digit
              code it shows.
            </p>
            {enrol.otpauth_uri ? (
              <QrCode value={enrol.otpauth_uri} />
            ) : enrol.qr_svg ? (
              // eslint-disable-next-line @next/next/no-img-element
              <img
                alt="QR code for your authenticator app"
                width={160}
                height={160}
                src={`data:image/svg+xml;base64,${enrol.qr_svg}`}
                className="rounded-lg border border-line bg-white p-2"
              />
            ) : null}
            <p className="break-all font-mono text-[13px] font-bold" aria-label="Setup key">
              {enrol.secret}
            </p>
            <Field label="Authentication code" required>
              <Input
                data-testid="field-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={7}
                value={code}
                onChange={(e) => setCode(e.target.value)}
                className="max-w-[200px] tracking-[0.3em]"
              />
            </Field>
            <div className="flex gap-2.5">
              <Button
                type="submit"
                loading={busy}
                disabled={code.replace(/\s/g, '').length < 6}
                data-testid="btn-mfa-confirm"
              >
                Turn on
              </Button>
              <Button type="button" variant="outline" onClick={() => setEnrol(null)}>
                Cancel
              </Button>
            </div>
          </form>
        ) : enabled ? (
          <p className="text-sm text-muted">
            Two-factor sign in is on for your account. To change your device, ask your HR administrator to
            reset it.
          </p>
        ) : (
          <Button onClick={start} loading={busy} data-testid="btn-mfa-enrol">
            Set up authenticator app
          </Button>
        )}
      </div>
    </Panel>
  );
}
