'use client';

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/Button';
import { Field, Select, Textarea } from '@/components/ui/Form';
import { Modal } from '@/components/ui/Modal';
import { useToast } from '@/components/ui/Toast';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDateTime } from '@/lib/format';
import { useImpersonate } from '@/lib/platform/queries';

export interface SupportSession {
  tenantId: string;
  tenantName: string;
  tenantSlug: string;
  asUser?: string | undefined;
  expiresAt: string;
  /** Held in memory only, never in web storage. Used once to open the tenant console. */
  token?: string | undefined;
}

interface Ctx {
  session: SupportSession | null;
  start: (s: SupportSession) => void;
  end: () => void;
}
const ImpersonationContext = createContext<Ctx | null>(null);

export function ImpersonationProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<SupportSession | null>(null);
  const start = useCallback((s: SupportSession) => setSession(s), []);
  const end = useCallback(() => setSession(null), []);
  const value = useMemo(() => ({ session, start, end }), [session, start, end]);
  return <ImpersonationContext.Provider value={value}>{children}</ImpersonationContext.Provider>;
}

export function useSupportSession(): Ctx {
  const v = useContext(ImpersonationContext);
  if (!v) throw new Error('useSupportSession must be used inside <ImpersonationProvider>');
  return v;
}

/** Banner shown on every platform page while a read-only support session is open. */
export function ImpersonationBanner() {
  const { session, end } = useSupportSession();
  const [opening, setOpening] = useState(false);
  const toast = useToast();
  if (!session) return null;
  const open = async () => {
    setOpening(true);
    try {
      const res = await fetch('/session/impersonate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: session.token, expires_at: session.expiresAt }),
      });
      if (!res.ok) throw new Error('open failed');
      window.location.assign('/admin');
    } catch {
      toast.error('Could not open the tenant console');
      setOpening(false);
    }
  };
  return (
    <div
      data-testid="impersonation-banner"
      role="status"
      className="flex flex-wrap items-center gap-3 bg-coral px-4 py-2 text-sm font-semibold text-navy lg:px-8"
    >
      <span className="font-extrabold">Read-only support session</span>
      <span>
        {session.tenantName}
        {session.asUser ? ` as ${session.asUser}` : ''} until {formatDateTime(session.expiresAt)}. Every
        action is audited and the tenant is notified.
      </span>
      <span className="ml-auto flex gap-2">
        {session.token ? (
          <Button
            size="sm"
            variant="outline"
            onClick={open}
            loading={opening}
            data-testid="btn-open-tenant-console"
          >
            Open tenant console
          </Button>
        ) : null}
        <Button size="sm" variant="outline" onClick={end} data-testid="btn-end-session">
          Dismiss
        </Button>
      </span>
    </div>
  );
}

const MINUTES = ['5', '10', '15', '20', '30'];

/** Reason and duration, then a read-only token. Used from the tenant list and the tenant page. */
export function ImpersonateDialog({
  tenant,
  onClose,
}: {
  tenant: { id: string; name: string; slug: string } | null;
  onClose: () => void;
}) {
  const toast = useToast();
  const { start } = useSupportSession();
  const imp = useImpersonate(tenant?.id ?? '');
  const [reason, setReason] = useState('');
  const [minutes, setMinutes] = useState('15');
  const [errors, setErrors] = useState<Record<string, string>>({});

  const close = () => {
    setReason('');
    setErrors({});
    onClose();
  };
  const submit = () => {
    if (!tenant) return;
    const e: Record<string, string> = {};
    if (reason.trim().length < 10) e.reason = 'Enter at least 10 characters. The tenant sees this.';
    setErrors(e);
    if (Object.keys(e).length) return;
    imp.mutate(
      { reason: reason.trim(), minutes: Number(minutes) },
      {
        onSuccess: (r) => {
          start({
            tenantId: tenant.id,
            tenantName: tenant.name,
            tenantSlug: tenant.slug,
            asUser: r.as_user?.email,
            expiresAt: r.expires_at,
            token: r.access_token ?? undefined,
          });
          toast.success('Support session started', `Read-only until ${formatDateTime(r.expires_at)}.`);
          close();
        },
        onError: (err) => {
          if (isApiError(err) && err.isValidation) {
            setErrors({ reason: err.fieldErrors.reason ?? '', minutes: err.fieldErrors.minutes ?? '' });
          } else toast.error('Request failed', errorMessage(err));
        },
      },
    );
  };

  return (
    <Modal
      data-testid="dialog-impersonate"
      open={tenant !== null}
      onClose={close}
      title={tenant ? `Support session for ${tenant.name}` : 'Support session'}
      description="You see the tenant read-only. The session is time-boxed, fully audited and the tenant owners are notified."
      footer={
        <>
          <Button variant="outline" onClick={close} data-testid="btn-cancel">
            Cancel
          </Button>
          <Button loading={imp.isPending} onClick={submit} data-testid="btn-submit">
            Start session
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <Field
          name="reason"
          label="Reason"
          required
          error={errors.reason || null}
          hint="At least 10 characters."
        >
          <Textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={3} />
        </Field>
        <Field name="minutes" label="Duration (minutes)" required error={errors.minutes || null}>
          <Select value={minutes} onChange={(e) => setMinutes(e.target.value)}>
            {MINUTES.map((m) => (
              <option key={m} value={m}>
                {m}
              </option>
            ))}
          </Select>
        </Field>
      </div>
    </Modal>
  );
}
