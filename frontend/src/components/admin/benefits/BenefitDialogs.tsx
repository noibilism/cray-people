'use client';

import { useEffect, useState } from 'react';
import { Checkbox, Input, Select, Textarea } from '@/components/ui/Form';
import {
  useProviders,
  useSavePlan,
  useSaveProvider,
  useStartOpenEnrolment,
} from '@/features/admin-benefits/hooks';
import type { BenefitPlan } from '@/features/admin-benefits/schemas';
import { CURRENCY_OPTIONS, fromMinor, splitApiError, toMinor } from '@/features/workflow/util';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { FormDialog, FormField } from '@/components/admin/workflow/dialogs';

type Errors = Record<string, string>;

function useSubmit<T>(run: (v: T) => Promise<unknown>, done: () => void) {
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState<string | null>(null);
  return {
    errors,
    formError,
    setErrors,
    reset: () => {
      setErrors({});
      setFormError(null);
    },
    async go(v: T, local: Errors) {
      setErrors(local);
      setFormError(null);
      if (Object.keys(local).length) return;
      try {
        await run(v);
        done();
      } catch (e) {
        const s = splitApiError(e);
        setErrors(s.fields);
        setFormError(s.form);
      }
    },
  };
}

export function PlanDialog({
  open,
  onClose,
  plan,
  currencyHint,
}: {
  open: boolean;
  onClose: () => void;
  plan: BenefitPlan | null;
  currencyHint?: string | null;
}) {
  const providers = useProviders();
  const save = useSavePlan(plan?.id);
  const fallback = useDefaultCurrency(currencyHint);
  const [f, setF] = useState({
    name: '',
    provider_id: '',
    premium: '',
    employer_premium: '',
    currency: fallback,
    description: '',
    active: true,
  });
  const sub = useSubmit((b: Record<string, unknown>) => save.mutateAsync(b), onClose);

  useEffect(() => {
    if (!open) return;
    const cur = plan?.currency || fallback;
    setF({
      name: plan?.name ?? '',
      provider_id: plan?.provider_id ?? '',
      premium: fromMinor(plan?.premium_minor, cur),
      employer_premium: fromMinor(plan?.employer_premium_minor, cur),
      currency: cur,
      description: plan?.description ?? '',
      active: plan?.active ?? true,
    });
    sub.reset();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, plan]);

  const submit = () => {
    const errs: Errors = {};
    if (!f.name.trim()) errs.name = 'Name is required';
    if (!f.provider_id) errs.provider = 'Choose a provider';
    const prem = toMinor(f.premium, f.currency);
    if (prem === null) errs.premium = 'Enter the monthly premium, for example 25000';
    const emp = f.employer_premium.trim() ? toMinor(f.employer_premium, f.currency) : 0;
    if (emp === null) errs.employer_premium = 'Enter an amount like 40000';
    void sub.go(
      {
        name: f.name.trim(),
        provider_id: f.provider_id,
        premium_minor: prem,
        employer_premium_minor: emp,
        currency: f.currency,
        description: f.description.trim() || undefined,
        active: f.active,
      },
      errs,
    );
  };

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      testid="plan"
      title={plan ? 'Edit plan' : 'Add plan'}
      description="Premiums are per employee per month."
      loading={save.isPending}
      error={sub.formError}
      onSubmit={submit}
    >
      <FormField name="name" label="Plan name" required error={sub.errors.name}>
        <Input
          data-testid="field-name"
          value={f.name}
          onChange={(e) => setF({ ...f, name: e.target.value })}
        />
      </FormField>
      <FormField
        name="provider"
        label="Provider"
        required
        error={sub.errors.provider ?? sub.errors.provider_id}
      >
        <Select
          data-testid="field-provider"
          value={f.provider_id}
          onChange={(e) => setF({ ...f, provider_id: e.target.value })}
        >
          <option value="">Select a provider</option>
          {(providers.data?.data ?? []).map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </Select>
      </FormField>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField
          name="premium"
          label="Employee pays"
          required
          error={sub.errors.premium ?? sub.errors.premium_minor}
        >
          <Input
            data-testid="field-premium"
            inputMode="decimal"
            value={f.premium}
            onChange={(e) => setF({ ...f, premium: e.target.value })}
          />
        </FormField>
        <FormField name="employer_premium" label="Company pays" error={sub.errors.employer_premium}>
          <Input
            data-testid="field-employer_premium"
            inputMode="decimal"
            value={f.employer_premium}
            onChange={(e) => setF({ ...f, employer_premium: e.target.value })}
          />
        </FormField>
      </div>
      <FormField name="currency" label="Currency">
        <Select
          data-testid="field-currency"
          value={f.currency}
          onChange={(e) => setF({ ...f, currency: e.target.value })}
        >
          {[...new Set([f.currency, ...CURRENCY_OPTIONS])].map((c) => (
            <option key={c}>{c}</option>
          ))}
        </Select>
      </FormField>
      <FormField name="description" label="Coverage notes">
        <Textarea
          data-testid="field-description"
          rows={3}
          value={f.description}
          onChange={(e) => setF({ ...f, description: e.target.value })}
        />
      </FormField>
      {plan ? (
        <Checkbox
          label="Plan is open for new enrolments"
          checked={f.active}
          onChange={(e) => setF({ ...f, active: e.target.checked })}
          data-testid="field-active"
        />
      ) : null}
    </FormDialog>
  );
}

export function ProviderDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const save = useSaveProvider();
  const [f, setF] = useState({ name: '', type: 'hmo', contact_email: '', phone: '' });
  const sub = useSubmit((b: Record<string, unknown>) => save.mutateAsync(b), onClose);
  useEffect(() => {
    if (open) {
      setF({ name: '', type: 'hmo', contact_email: '', phone: '' });
      sub.reset();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const submit = () => {
    const errs: Errors = {};
    if (!f.name.trim()) errs.name = 'Name is required';
    if (f.contact_email && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(f.contact_email))
      errs.contact_email = 'Enter a valid email';
    void sub.go({ ...f, name: f.name.trim() }, errs);
  };
  return (
    <FormDialog
      open={open}
      onClose={onClose}
      testid="provider"
      title="Add provider"
      loading={save.isPending}
      error={sub.formError}
      onSubmit={submit}
    >
      <FormField name="name" label="Provider name" required error={sub.errors.name}>
        <Input
          data-testid="field-name"
          value={f.name}
          onChange={(e) => setF({ ...f, name: e.target.value })}
        />
      </FormField>
      <FormField name="type" label="Type">
        <Select
          data-testid="field-type"
          value={f.type}
          onChange={(e) => setF({ ...f, type: e.target.value })}
        >
          <option value="hmo">HMO</option>
          <option value="insurer">Insurer</option>
          <option value="pension">Pension administrator</option>
          <option value="other">Other</option>
        </Select>
      </FormField>
      <FormField name="contact_email" label="Contact email" error={sub.errors.contact_email}>
        <Input
          data-testid="field-contact_email"
          type="email"
          value={f.contact_email}
          onChange={(e) => setF({ ...f, contact_email: e.target.value })}
        />
      </FormField>
      <FormField name="phone" label="Phone" error={sub.errors.phone}>
        <Input
          data-testid="field-phone"
          type="tel"
          value={f.phone}
          onChange={(e) => setF({ ...f, phone: e.target.value })}
        />
      </FormField>
    </FormDialog>
  );
}

export function OpenEnrolmentDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const save = useStartOpenEnrolment();
  const year = new Date().getFullYear() + 1;
  const [f, setF] = useState({ name: `Open enrolment ${year}`, opens_on: '', closes_on: '' });
  const sub = useSubmit((b: Record<string, unknown>) => save.mutateAsync(b), onClose);
  useEffect(() => {
    if (open) sub.reset();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const submit = () => {
    const errs: Errors = {};
    if (!f.name.trim()) errs.name = 'Name is required';
    if (!f.opens_on) errs.opens_on = 'Choose an opening date';
    if (!f.closes_on) errs.closes_on = 'Choose a closing date';
    else if (f.opens_on && f.closes_on < f.opens_on)
      errs.closes_on = 'Closing date must be after the opening date';
    void sub.go({ ...f, name: f.name.trim() }, errs);
  };
  return (
    <FormDialog
      open={open}
      onClose={onClose}
      testid="open-enrolment"
      title="Start open enrolment"
      description="Employees who do not choose keep their current plan."
      submitLabel="Start enrolment"
      loading={save.isPending}
      error={sub.formError}
      onSubmit={submit}
    >
      <FormField name="name" label="Name" required error={sub.errors.name}>
        <Input
          data-testid="field-name"
          value={f.name}
          onChange={(e) => setF({ ...f, name: e.target.value })}
        />
      </FormField>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField name="opens_on" label="Opens" required error={sub.errors.opens_on}>
          <Input
            data-testid="field-opens_on"
            type="date"
            value={f.opens_on}
            onChange={(e) => setF({ ...f, opens_on: e.target.value })}
          />
        </FormField>
        <FormField name="closes_on" label="Closes" required error={sub.errors.closes_on}>
          <Input
            data-testid="field-closes_on"
            type="date"
            value={f.closes_on}
            onChange={(e) => setF({ ...f, closes_on: e.target.value })}
          />
        </FormField>
      </div>
    </FormDialog>
  );
}
