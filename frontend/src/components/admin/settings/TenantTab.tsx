'use client';

import { useEffect, useState } from 'react';
import { Button, Chip, ErrorState, Panel, SkeletonRows, Switch, useToast } from '@/components/ui';
import { useTenantSettings, useUpdateTenant } from '@/features/settings/hooks';
import { MFA_POLICIES } from '@/features/settings/schemas';
import { errorMessage, isApiError } from '@/lib/errors';
import { PickField, SelectField, TextField, CanSettings } from '../people/form';

const DAYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'];
const HEX = /^#[0-9a-fA-F]{6}$/;
const SERVER_FIELD: Record<string, string> = {
  'branding.primary_color': 'brand-primary',
  'branding.accent_color': 'brand-accent',
  'branding.logo_url': 'logo_url',
  'settings.mfa_policy': 'mfa-policy',
  'settings.retention_days': 'retention_days',
  'settings.email_sender': 'email_sender',
  'settings.careers_slug': 'careers_slug',
  'settings.fiscal_year_start': 'fiscal_year_start',
  'settings.working_week': 'working_week',
  'settings.currencies': 'currencies',
};

export function TenantTab() {
  const q = useTenantSettings();
  const save = useUpdateTenant();
  const toast = useToast();
  const [v, setV] = useState({
    name: '', default_currency: '', country: '', logo_url: '', primary: '#0B2E66', accent: '#F6CD58', mfa: 'optional',
    retention_days: '', email_sender: '', careers_slug: '', fiscal_year_start: '', week: [] as string[], support: false,
  });
  const [errors, setErrors] = useState<Record<string, string>>({});

  useEffect(() => {
    const t = q.data;
    if (!t) return;
    setV({
      name: t.name,
      default_currency: t.default_currency ?? '',
      country: t.country ?? '',
      logo_url: t.branding?.logo_url ?? '',
      primary: t.branding?.primary_color ?? '#0B2E66',
      accent: t.branding?.accent_color ?? '#F6CD58',
      mfa: t.settings?.mfa_policy ?? 'optional',
      retention_days: t.settings?.retention_days != null ? String(t.settings.retention_days) : '',
      email_sender: t.settings?.email_sender ?? '',
      careers_slug: t.settings?.careers_slug ?? '',
      fiscal_year_start: t.settings?.fiscal_year_start ?? '',
      week: t.settings?.working_week ?? ['mon', 'tue', 'wed', 'thu', 'fri'],
      support: Boolean(t.allow_support_access),
    });
  }, [q.data]);
  const set = <K extends keyof typeof v>(k: K) => (val: (typeof v)[K]) => setV((s) => ({ ...s, [k]: val }));

  if (q.isLoading) return <SkeletonRows rows={6} />;
  if (q.isError || !q.data)
    return <ErrorState message={errorMessage(q.error)} {...(isApiError(q.error) && q.error.requestId ? { requestId: q.error.requestId } : {})} onRetry={() => void q.refetch()} />;

  const submit = () => {
    const e: Record<string, string> = {};
    if (!v.name.trim()) e.name = 'Company name is required';
    if (v.default_currency && !/^[A-Za-z]{3}$/.test(v.default_currency)) e.default_currency = 'Use a 3 letter currency code';
    if (v.country && !/^[A-Za-z]{2}$/.test(v.country)) e.country = 'Use a 2 letter country code';
    if (!HEX.test(v.primary)) e['brand-primary'] = 'Use a hex colour like #0B2E66';
    if (!HEX.test(v.accent)) e['brand-accent'] = 'Use a hex colour like #F6CD58';
    if (v.retention_days && !(Number(v.retention_days) >= 30 && Number(v.retention_days) <= 3650)) e.retention_days = 'Between 30 and 3650 days';
    if (v.email_sender && !/^\S+@\S+\.\S+$/.test(v.email_sender)) e.email_sender = 'Enter a valid email address';
    if (v.fiscal_year_start && !/^\d{2}-\d{2}$/.test(v.fiscal_year_start)) e.fiscal_year_start = 'Use MM-DD';
    setErrors(e);
    if (Object.keys(e).length) return;
    const settings: Record<string, unknown> = { mfa_policy: v.mfa, working_week: v.week };
    if (v.retention_days) settings.retention_days = Number(v.retention_days);
    if (v.email_sender) settings.email_sender = v.email_sender;
    if (v.careers_slug) settings.careers_slug = v.careers_slug;
    if (v.fiscal_year_start) settings.fiscal_year_start = v.fiscal_year_start;
    save.mutate(
      {
        name: v.name.trim(),
        ...(v.default_currency ? { default_currency: v.default_currency.toUpperCase() } : {}),
        ...(v.country ? { country: v.country.toUpperCase() } : {}),
        allow_support_access: v.support,
        branding: { ...(v.logo_url ? { logo_url: v.logo_url } : {}), primary_color: v.primary, accent_color: v.accent },
        settings,
      },
      {
        onSuccess: () => toast.success('Settings saved'),
        onError: (err) => {
          if (isApiError(err) && err.isValidation && Object.keys(err.fieldErrors).length) {
            const m: Record<string, string> = {};
            for (const [k, msg] of Object.entries(err.fieldErrors)) m[SERVER_FIELD[k] ?? k] = msg;
            setErrors(m);
          } else toast.error('Could not save settings', errorMessage(err));
        },
      },
    );
  };

  const modules = Array.isArray(q.data.modules) ? q.data.modules : Object.entries(q.data.modules ?? {}).filter(([, on]) => on).map(([k]) => k);

  return (
    <form
      className="flex flex-col gap-5"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <Panel title="Company and branding" description="Shown on the portal, payslips and emails.">
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField name="name" label="Company name" required value={v.name} onChange={set('name')} error={errors.name} />
          <TextField name="logo_url" label="Logo URL" value={v.logo_url} onChange={set('logo_url')} error={errors.logo_url} hint="https link or a site path" />
          <TextField name="brand-primary" label="Primary colour" value={v.primary} onChange={set('primary')} error={errors['brand-primary']} />
          <TextField name="brand-accent" label="Accent colour" value={v.accent} onChange={set('accent')} error={errors['brand-accent']} />
        </div>
        <div className="mt-4 flex items-center gap-3 text-xs text-muted" aria-hidden="true">
          <span className="h-6 w-16 rounded" style={{ background: HEX.test(v.primary) ? v.primary : '#ccc' }} />
          <span className="h-6 w-16 rounded" style={{ background: HEX.test(v.accent) ? v.accent : '#ccc' }} />
          Preview
        </div>
      </Panel>
      <Panel title="Regional and security">
        <div className="grid gap-4 sm:grid-cols-2">
          <PickField kind="currency" name="default_currency" label="Default currency" value={v.default_currency} onChange={set('default_currency')} error={errors.default_currency} />
          <PickField kind="country" name="country" label="Country" value={v.country} onChange={set('country')} error={errors.country} />
          <SelectField name="mfa-policy" label="MFA policy" value={v.mfa} onChange={set('mfa')} options={MFA_POLICIES} error={errors['mfa-policy']} />
          <TextField name="retention_days" label="Data retention (days)" type="number" value={v.retention_days} onChange={set('retention_days')} error={errors.retention_days} />
          <TextField name="email_sender" label="Email sender" type="email" value={v.email_sender} onChange={set('email_sender')} error={errors.email_sender} />
          <TextField name="careers_slug" label="Careers page slug" value={v.careers_slug} onChange={set('careers_slug')} error={errors.careers_slug} />
          <TextField name="fiscal_year_start" label="Fiscal year starts (MM-DD)" value={v.fiscal_year_start} onChange={set('fiscal_year_start')} error={errors.fiscal_year_start} placeholder="01-01" />
        </div>
        <fieldset className="mt-4">
          <legend className="mb-1.5 text-[13px] font-bold">Working week</legend>
          <div className="flex flex-wrap gap-2">
            {DAYS.map((d) => {
              const on = v.week.includes(d);
              return (
                <label key={d} className={`flex h-9 cursor-pointer items-center rounded-full border px-3.5 text-[13px] font-bold capitalize ${on ? 'border-navy bg-navy text-white' : 'border-[#D5E2F5] bg-white text-muted'}`}>
                  <input type="checkbox" className="sr-only" checked={on} onChange={() => set('week')(on ? v.week.filter((x) => x !== d) : [...v.week, d])} data-testid={`field-day-${d}`} />
                  {d}
                </label>
              );
            })}
          </div>
        </fieldset>
        <div className="mt-5 flex items-center gap-3">
          <Switch checked={v.support} onChange={set('support')} label="Allow read-only platform support access" />
          <span className="text-sm font-semibold">Allow read-only platform support access (time-boxed, audited, you are notified)</span>
        </div>
      </Panel>
      <Panel title="Modules" description="Managed by your plan.">
        {modules.length ? (
          <div className="flex flex-wrap gap-2" data-testid="tenant-modules">
            {modules.map((m) => (
              <Chip key={m} kind="info">
                {m}
              </Chip>
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted">All modules on your plan are enabled.</p>
        )}
      </Panel>
      <CanSettings>
        <div>
          <Button type="submit" data-testid="btn-save" loading={save.isPending}>
            Save settings
          </Button>
        </div>
      </CanSettings>
    </form>
  );
}
