'use client';

import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { Breadcrumb } from '@/components/ui/Breadcrumb';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader } from '@/components/ui/Card';
import { Checkbox, Field, Input, Select } from '@/components/ui/Form';
import { Stepper } from '@/components/ui/Stepper';
import { useToast } from '@/components/ui/Toast';
import { api } from '@/lib/api';
import { ApiError, errorMessage } from '@/lib/errors';
import { slugify } from '@/lib/format';
import { usePlans } from '@/lib/platform/queries';
import { COUNTRIES, PLATFORM_MODULES, oneOf, platformTenantSchema } from '@/lib/schemas';

const STEPS = ['Company', 'Plan and modules', 'First admin', 'Review'];
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

export function NewTenantWizard() {
  const router = useRouter();
  const toast = useToast();
  const plans = usePlans();
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [key] = useState(() =>
    typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : String(Date.now()),
  );

  const [name, setName] = useState('');
  const [slug, setSlug] = useState('');
  const [slugTouched, setSlugTouched] = useState(false);
  const [country, setCountry] = useState('NG');
  const [currency, setCurrency] = useState('NGN');
  const [plan, setPlan] = useState('');
  const [maxEmployees, setMaxEmployees] = useState('');
  const [modules, setModules] = useState<string[]>(PLATFORM_MODULES.map((m) => m.key));
  const [adminName, setAdminName] = useState('');
  const [adminEmail, setAdminEmail] = useState('');

  const planList = useMemo(() => plans.data?.data ?? [], [plans.data]);
  const chosenPlan = planList.find((p) => p.code === plan);
  const validate = (s: number): Record<string, string> => {
    const e: Record<string, string> = {};
    if (s === 0) {
      if (name.trim().length < 2) e.name = 'Enter the company name';
      if (!/^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$/.test(slug))
        e.slug = 'Use 3 to 40 lowercase letters, numbers or hyphens';
    }
    if (s === 1) {
      if (!plan) e.plan = 'Choose a plan';
      if (maxEmployees && (!/^\d+$/.test(maxEmployees) || Number(maxEmployees) < 1))
        e.maxEmployees = 'Enter a whole number above zero';
      if (modules.length === 0) e.modules = 'Enable at least one module';
    }
    if (s === 2) {
      if (adminName.trim().length < 2) e.adminName = 'Enter the admin name';
      if (!EMAIL.test(adminEmail.trim())) e.adminEmail = 'Enter a valid email address';
    }
    return e;
  };

  const next = () => {
    const e = validate(step);
    setErrors(e);
    if (Object.keys(e).length === 0) setStep((s) => s + 1);
  };

  const create = async () => {
    setBusy(true);
    try {
      const tenant = await api.post(
        '/platform/tenants',
        {
          name: name.trim(),
          slug,
          plan,
          country,
          default_currency: currency,
          modules,
          limits: {
            max_employees: maxEmployees ? Number(maxEmployees) : (chosenPlan?.max_employees ?? null),
          },
        },
        { schema: oneOf(platformTenantSchema), idempotencyKey: key },
      );
      try {
        await api.post(`/platform/tenants/${tenant.id}/invite-admin`, {
          email: adminEmail.trim(),
          name: adminName.trim(),
        });
        toast.success('Tenant created', `Invitation sent to ${adminEmail.trim()}.`);
      } catch (err) {
        toast.error('Tenant created, invitation failed', errorMessage(err));
      }
      router.push(`/platform/tenants/${tenant.id}`);
    } catch (err) {
      if (err instanceof ApiError && err.isValidation) {
        const f = err.fieldErrors;
        setErrors({ name: f.name ?? '', slug: f.slug ?? '' });
        setStep(0);
      } else if (err instanceof ApiError && err.code === 'conflict') {
        setErrors({ slug: 'That slug is already taken' });
        setStep(0);
      } else toast.error('Could not create the tenant', errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-5">
      <Breadcrumb items={[{ label: 'Tenants', href: '/platform/tenants' }, { label: 'Create tenant' }]} />
      <PageHeader
        title="Create tenant"
        description="Set up a new company workspace and invite its first administrator."
      />
      <Stepper steps={STEPS} current={step} />
      <Card className="max-w-3xl">
        {step === 0 ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Company name" required error={errors.name} className="sm:col-span-2">
              <Input
                value={name}
                onChange={(e) => {
                  setName(e.target.value);
                  if (!slugTouched) setSlug(slugify(e.target.value));
                }}
                placeholder="Acme Holdings"
              />
            </Field>
            <Field
              label="Workspace slug"
              required
              error={errors.slug}
              hint={`Their address: ${slug || 'slug'}.${process.env.NEXT_PUBLIC_APP_DOMAIN ?? 'cray-people.app'}`}
              className="sm:col-span-2"
            >
              <Input
                value={slug}
                onChange={(e) => {
                  setSlugTouched(true);
                  setSlug(slugify(e.target.value));
                }}
                className="font-mono"
              />
            </Field>
            <Field label="Country">
              <Select
                value={country}
                onChange={(e) => {
                  setCountry(e.target.value);
                  const c = COUNTRIES.find((x) => x.code === e.target.value);
                  if (c) setCurrency(c.currency);
                }}
              >
                {COUNTRIES.map((c) => (
                  <option key={c.code} value={c.code}>
                    {c.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Default currency">
              <Select value={currency} onChange={(e) => setCurrency(e.target.value)}>
                {[...new Set(COUNTRIES.map((c) => c.currency))].map((c) => (
                  <option key={c}>{c}</option>
                ))}
              </Select>
            </Field>
          </div>
        ) : null}

        {step === 1 ? (
          <div className="space-y-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Plan" required error={errors.plan}>
                <Select value={plan} onChange={(e) => setPlan(e.target.value)}>
                  <option value="">Choose a plan</option>
                  {planList
                    .filter((p) => p.active)
                    .map((p) => (
                      <option key={p.id} value={p.code}>
                        {p.name}
                      </option>
                    ))}
                </Select>
              </Field>
              <Field
                label="Employee limit"
                error={errors.maxEmployees}
                hint={
                  chosenPlan?.max_employees
                    ? `Plan default: ${chosenPlan.max_employees}`
                    : 'Leave blank for the plan default'
                }
              >
                <Input
                  inputMode="numeric"
                  value={maxEmployees}
                  onChange={(e) => setMaxEmployees(e.target.value)}
                />
              </Field>
            </div>
            <fieldset>
              <legend className="mb-2 text-[13px] font-bold">Modules</legend>
              <div className="grid gap-3 sm:grid-cols-2">
                {PLATFORM_MODULES.map((m) => (
                  <Checkbox
                    key={m.key}
                    label={m.label}
                    checked={modules.includes(m.key)}
                    onChange={(e) =>
                      setModules((l) => (e.target.checked ? [...l, m.key] : l.filter((x) => x !== m.key)))
                    }
                  />
                ))}
              </div>
              {errors.modules ? (
                <p role="alert" className="mt-1 text-xs font-semibold text-bad">
                  {errors.modules}
                </p>
              ) : null}
            </fieldset>
          </div>
        ) : null}

        {step === 2 ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Admin name" required error={errors.adminName}>
              <Input value={adminName} onChange={(e) => setAdminName(e.target.value)} autoComplete="off" />
            </Field>
            <Field
              label="Admin email"
              required
              error={errors.adminEmail}
              hint="They get a link to set a password and enrol two-factor authentication."
            >
              <Input
                type="email"
                value={adminEmail}
                onChange={(e) => setAdminEmail(e.target.value)}
                autoComplete="off"
              />
            </Field>
          </div>
        ) : null}

        {step === 3 ? (
          <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
            {[
              ['Company', name],
              ['Address', `${slug}.${process.env.NEXT_PUBLIC_APP_DOMAIN ?? 'cray-people.app'}`],
              ['Country and currency', `${COUNTRIES.find((c) => c.code === country)?.name} · ${currency}`],
              ['Plan', chosenPlan?.name ?? plan],
              [
                'Employee limit',
                maxEmployees ||
                  (chosenPlan?.max_employees ? String(chosenPlan.max_employees) : 'Plan default'),
              ],
              ['Modules', `${modules.length} enabled`],
              ['First admin', `${adminName} (${adminEmail})`],
            ].map(([k, v]) => (
              <div key={k}>
                <dt className="text-xs font-semibold text-muted">{k}</dt>
                <dd className="mt-0.5 font-bold">{v}</dd>
              </div>
            ))}
          </dl>
        ) : null}

        <div className="mt-6 flex justify-between border-t border-line pt-5">
          <Button
            variant="outline"
            onClick={() => (step === 0 ? router.push('/platform/tenants') : setStep((s) => s - 1))}
            disabled={busy}
          >
            {step === 0 ? 'Cancel' : 'Back'}
          </Button>
          {step < STEPS.length - 1 ? (
            <Button onClick={next}>Continue</Button>
          ) : (
            <Button onClick={create} loading={busy}>
              Create tenant and send invite
            </Button>
          )}
        </div>
      </Card>
    </div>
  );
}
