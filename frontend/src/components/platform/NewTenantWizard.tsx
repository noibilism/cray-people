'use client';

import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { Breadcrumb } from '@/components/ui/Breadcrumb';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { CountrySelect, CurrencySelect } from '@/components/selects';
import { Checkbox, Field, Input, Select } from '@/components/ui/Form';
import { useCountries } from '@/features/refs/hooks';
import { useToast } from '@/components/ui/Toast';
import { api } from '@/lib/api';
import { ApiError, errorMessage } from '@/lib/errors';
import { slugify } from '@/lib/format';
import { usePlans } from '@/lib/platform/queries';
import { PLATFORM_MODULES, limitsToApi, oneOf, platformTenantSchema } from '@/lib/schemas';

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/** One page: company, plan and modules, optional first administrator. */
export function NewTenantWizard() {
  const router = useRouter();
  const toast = useToast();
  const plans = usePlans();
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [key] = useState(() =>
    typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : String(Date.now()),
  );

  const [name, setName] = useState('');
  const [slug, setSlug] = useState('');
  const [slugTouched, setSlugTouched] = useState(false);
  const countries = useCountries();
  const [country, setCountry] = useState('NG');
  const [currency, setCurrency] = useState('NGN');
  const [plan, setPlan] = useState('');
  const [maxEmployees, setMaxEmployees] = useState('');
  const [modules, setModules] = useState<string[]>(PLATFORM_MODULES.map((m) => m.key));
  const [adminName, setAdminName] = useState('');
  const [adminEmail, setAdminEmail] = useState('');

  const planList = useMemo(() => (plans.data?.data ?? []).filter((p) => p.active), [plans.data]);
  const planId = plan || planList[0]?.id || '';
  const chosenPlan = planList.find((p) => p.id === planId);

  const validate = (): Record<string, string> => {
    const e: Record<string, string> = {};
    if (name.trim().length < 2) e.name = 'Enter the company name';
    if (!/^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$/.test(slug))
      e.slug = 'Use 3 to 40 lowercase letters, numbers or hyphens';
    if (!planId) e.plan_id = 'Choose a plan';
    if (maxEmployees && (!/^\d+$/.test(maxEmployees) || Number(maxEmployees) < 1))
      e.max_employees = 'Enter a whole number above zero';
    if (modules.length === 0) e.modules = 'Enable at least one module';
    if (adminName.trim() || adminEmail.trim()) {
      if (adminName.trim().length < 2) e.admin_name = 'Enter the admin name';
      if (!EMAIL.test(adminEmail.trim())) e.admin_email = 'Enter a valid email address';
    }
    return e;
  };

  const create = async () => {
    const e = validate();
    setErrors(e);
    if (Object.keys(e).length) return;
    setBusy(true);
    try {
      const limits = limitsToApi({
        max_employees: maxEmployees ? Number(maxEmployees) : (chosenPlan?.max_employees ?? null),
      });
      const tenant = await api.post(
        '/platform/tenants',
        {
          name: name.trim(),
          slug,
          plan_id: planId,
          country,
          default_currency: currency,
          modules,
          limits,
          ...(adminEmail.trim() ? { admin: { email: adminEmail.trim(), name: adminName.trim() } } : {}),
        },
        { schema: oneOf(platformTenantSchema), idempotencyKey: key },
      );
      toast.success(
        'Tenant created',
        adminEmail.trim() ? `Invitation sent to ${adminEmail.trim()}.` : undefined,
      );
      router.push(`/platform/tenants/${tenant.id}`);
    } catch (err) {
      if (err instanceof ApiError && err.isValidation) {
        const f = err.fieldErrors;
        setErrors({
          name: f.name ?? '',
          slug: f.slug ?? '',
          plan_id: f.plan_id ?? '',
          max_employees: f['limits.max_employees'] ?? f.limits ?? '',
          admin_email: f['admin.email'] ?? '',
          admin_name: f['admin.name'] ?? '',
        });
      } else if (err instanceof ApiError && err.code === 'conflict') {
        setErrors({ slug: 'That slug is already taken' });
      } else toast.error('Could not create the tenant', errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div data-testid="page-platform-tenants-new" className="space-y-5">
      <Breadcrumb items={[{ label: 'Tenants', href: '/platform/tenants' }, { label: 'Create tenant' }]} />
      <PageHeader
        title="Create tenant"
        description="Set up a new company workspace. Add its first administrator now or invite them later."
      />
      <form
        className="max-w-3xl space-y-5"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          void create();
        }}
      >
        <Panel title="Company">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              name="name"
              label="Company name"
              required
              error={errors.name || null}
              className="sm:col-span-2"
            >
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
              name="slug"
              label="Workspace slug"
              required
              error={errors.slug || null}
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
            <Field name="country" label="Country">
              <CountrySelect
                name="country"
                data-testid="field-country"
                value={country}
                required
                onChange={(code) => {
                  setCountry(code);
                  const c = countries?.find((x) => x.code === code);
                  if (c) setCurrency(c.currency);
                }}
              />
            </Field>
            <Field name="default_currency" label="Default currency">
              <CurrencySelect
                name="default_currency"
                data-testid="field-default_currency"
                value={currency}
                required
                onChange={setCurrency}
              />
            </Field>
          </div>
        </Panel>

        <Panel title="Plan and modules">
          <div className="space-y-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field name="plan_id" label="Plan" required error={errors.plan_id || null}>
                <Select value={planId} onChange={(e) => setPlan(e.target.value)}>
                  {planList.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field
                name="max_employees"
                label="Employee limit"
                error={errors.max_employees || null}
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
        </Panel>

        <Panel
          title="First administrator"
          description="Optional. They get a link to set a password and enrol two-factor sign in."
        >
          <div className="grid gap-4 sm:grid-cols-2">
            <Field name="admin_name" label="Admin name" error={errors.admin_name || null}>
              <Input value={adminName} onChange={(e) => setAdminName(e.target.value)} autoComplete="off" />
            </Field>
            <Field name="admin_email" label="Admin email" error={errors.admin_email || null}>
              <Input
                type="email"
                value={adminEmail}
                onChange={(e) => setAdminEmail(e.target.value)}
                autoComplete="off"
              />
            </Field>
          </div>
        </Panel>

        <Card className="flex justify-between" padded>
          <Button variant="outline" onClick={() => router.push('/platform/tenants')} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" loading={busy} data-testid="btn-create-tenant">
            Create tenant
          </Button>
        </Card>
      </form>
    </div>
  );
}
