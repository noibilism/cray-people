'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { TenantStatusChip } from './TenantStatus';
import { Avatar } from '@/components/ui/Avatar';
import { Breadcrumb } from '@/components/ui/Breadcrumb';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { Chip } from '@/components/ui/Chip';
import { ErrorState } from '@/components/ui/EmptyState';
import { Checkbox, Field, Input, Select, Switch, Textarea } from '@/components/ui/Form';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { Modal } from '@/components/ui/Modal';
import { Progress } from '@/components/ui/Progress';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { Tabs } from '@/components/ui/Tabs';
import { useToast } from '@/components/ui/Toast';
import { AreaChart } from '@/components/charts/AreaChart';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatBytes, formatDate, formatDateTime, formatNumber, formatRelative } from '@/lib/format';
import {
  useAudit,
  useImpersonate,
  useTenant,
  useTenantAction,
  useTenantUsage,
  useUpdateTenant,
} from '@/lib/platform/queries';
import { COUNTRIES, PLATFORM_MODULES, type PlatformTenant } from '@/lib/schemas';

const TABS = ['overview', 'branding', 'limits', 'modules', 'usage', 'activity'] as const;
type Tab = (typeof TABS)[number];

export function TenantDetail({ id }: { id: string }) {
  const params = useSearchParams();
  const tab = (TABS as readonly string[]).includes(params.get('tab') ?? '')
    ? (params.get('tab') as Tab)
    : 'overview';
  const q = useTenant(id);

  if (q.isLoading) return <SkeletonRows rows={5} />;
  if (q.isError || !q.data) {
    return (
      <Card>
        <ErrorState
          title={isApiError(q.error) && q.error.status === 404 ? 'Tenant not found' : 'Could not load tenant'}
          message={errorMessage(q.error)}
          onRetry={() => q.refetch()}
        />
      </Card>
    );
  }
  const t = q.data;
  const base = `/platform/tenants/${id}`;
  return (
    <div className="space-y-5">
      <Breadcrumb items={[{ label: 'Tenants', href: '/platform/tenants' }, { label: t.name }]} />
      <PageHeader
        title={
          <span className="flex items-center gap-3">
            <Avatar name={t.name} size={44} /> {t.name} <TenantStatusChip status={t.status} />
          </span>
        }
        description={<span className="font-mono">{t.slug}</span>}
        actions={<TenantActions tenant={t} />}
      />
      {t.status === 'pending_deletion' ? (
        <div
          role="alert"
          className="rounded-card border border-[#F5C2C2] bg-bad-bg px-4 py-3 text-sm font-semibold text-bad"
        >
          Scheduled for permanent deletion on {formatDate(t.deletion_scheduled_for)}. Cancel the deletion to
          keep this tenant.
        </div>
      ) : null}
      <Tabs
        label="Tenant sections"
        active={`${base}?tab=${tab}`}
        items={TABS.map((x) => ({ label: x[0]!.toUpperCase() + x.slice(1), href: `${base}?tab=${x}` }))}
      />
      {tab === 'overview' ? <Overview t={t} /> : null}
      {tab === 'branding' ? <Branding t={t} /> : null}
      {tab === 'limits' ? <Limits t={t} /> : null}
      {tab === 'modules' ? <Modules t={t} /> : null}
      {tab === 'usage' ? <Usage id={id} /> : null}
      {tab === 'activity' ? <Activity t={t} /> : null}
    </div>
  );
}

function Overview({ t }: { t: PlatformTenant }) {
  const country = COUNTRIES.find((c) => c.code === t.country);
  return (
    <div className="grid gap-5 lg:grid-cols-3">
      <KpiGrid className="lg:col-span-3">
        <Kpi
          label="Employees"
          value={formatNumber(t.employees ?? 0)}
          sub={t.limits.max_employees ? `of ${formatNumber(t.limits.max_employees)} allowed` : 'no limit set'}
        />
        <Kpi label="Active users" value={formatNumber(t.active_users ?? 0)} sub="signed in, last 30 days" />
        <Kpi label="Entities" value={formatNumber(t.entities ?? 0)} sub="legal companies" />
        <Kpi
          label="Last activity"
          value={
            <span className="text-xl">
              {t.last_activity_at ? formatRelative(t.last_activity_at) : 'Never'}
            </span>
          }
          sub={t.last_activity_at ? formatDateTime(t.last_activity_at) : undefined}
        />
      </KpiGrid>
      <Panel title="Details" className="lg:col-span-2">
        <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
          {[
            [
              'Plan',
              <span key="p" className="capitalize">
                {t.plan}
              </span>,
            ],
            ['Country', country?.name ?? t.country ?? '-'],
            ['Default currency', t.default_currency ?? '-'],
            ['Created', formatDate(t.created_at)],
            ['Modules', `${t.modules.length} enabled`],
            ['Impersonation', t.impersonation_allowed ? 'Allowed by tenant' : 'Not allowed by tenant'],
          ].map(([k, v]) => (
            <div key={String(k)}>
              <dt className="text-xs font-semibold text-muted">{k}</dt>
              <dd className="mt-0.5 font-bold">{v}</dd>
            </div>
          ))}
        </dl>
      </Panel>
      <Panel title="Data boundary">
        <p className="text-sm text-muted">
          Platform admins see usage and health only. Payroll, salary, bank details and HR documents are never
          readable from this console.
        </p>
      </Panel>
    </div>
  );
}

function Branding({ t }: { t: PlatformTenant }) {
  const toast = useToast();
  const update = useUpdateTenant(t.id);
  const [logo, setLogo] = useState(t.branding.logo_url ?? '');
  const [primary, setPrimary] = useState(t.branding.primary_color ?? '#0B2E66');
  const [accent, setAccent] = useState(t.branding.accent_color ?? '#F6CD58');
  const [name, setName] = useState(t.name);
  const hex = /^#[0-9a-fA-F]{6}$/;
  const valid =
    hex.test(primary) && hex.test(accent) && name.trim().length > 1 && (!logo || /^https:\/\//.test(logo));
  return (
    <Panel title="Branding" description="Shown on the tenant sign-in page and portal header.">
      <form
        className="grid max-w-2xl gap-4 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault();
          update.mutate(
            {
              name: name.trim(),
              branding: { logo_url: logo || null, primary_color: primary, accent_color: accent },
            },
            {
              onSuccess: () => toast.success('Branding saved'),
              onError: (err) => toast.error('Could not save', errorMessage(err)),
            },
          );
        }}
      >
        <Field label="Display name" className="sm:col-span-2">
          <Input value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field
          label="Logo URL"
          hint="HTTPS image address"
          error={logo && !/^https:\/\//.test(logo) ? 'Must start with https://' : null}
          className="sm:col-span-2"
        >
          <Input value={logo} onChange={(e) => setLogo(e.target.value)} placeholder="https://" />
        </Field>
        <Field label="Primary colour" error={hex.test(primary) ? null : 'Use a hex colour like #0B2E66'}>
          <div className="flex gap-2">
            <input
              type="color"
              aria-label="Pick primary colour"
              value={hex.test(primary) ? primary : '#0B2E66'}
              onChange={(e) => setPrimary(e.target.value.toUpperCase())}
              className="h-10 w-12 rounded-ctl border border-[#D5E2F5] bg-white p-1"
            />
            <Input value={primary} onChange={(e) => setPrimary(e.target.value)} className="font-mono" />
          </div>
        </Field>
        <Field label="Accent colour" error={hex.test(accent) ? null : 'Use a hex colour like #F6CD58'}>
          <div className="flex gap-2">
            <input
              type="color"
              aria-label="Pick accent colour"
              value={hex.test(accent) ? accent : '#F6CD58'}
              onChange={(e) => setAccent(e.target.value.toUpperCase())}
              className="h-10 w-12 rounded-ctl border border-[#D5E2F5] bg-white p-1"
            />
            <Input value={accent} onChange={(e) => setAccent(e.target.value)} className="font-mono" />
          </div>
        </Field>
        <div
          className="flex items-center gap-3 rounded-xl border border-line p-4 sm:col-span-2"
          aria-label="Preview"
        >
          <span
            className="flex h-10 w-10 items-center justify-center rounded-lg text-sm font-extrabold"
            style={{
              background: hex.test(primary) ? primary : '#0B2E66',
              color: hex.test(accent) ? accent : '#F6CD58',
            }}
          >
            {name.slice(0, 1) || 'C'}
          </span>
          <span className="font-extrabold">{name}</span>
        </div>
        <div className="sm:col-span-2">
          <Button type="submit" loading={update.isPending} disabled={!valid}>
            Save branding
          </Button>
        </div>
      </form>
    </Panel>
  );
}

function Limits({ t }: { t: PlatformTenant }) {
  const toast = useToast();
  const update = useUpdateTenant(t.id);
  const [plan, setPlan] = useState(t.plan);
  const [emp, setEmp] = useState(String(t.limits.max_employees ?? ''));
  const [ent, setEnt] = useState(String(t.limits.max_entities ?? ''));
  const [gb, setGb] = useState(String(t.limits.storage_gb ?? ''));
  const num = (s: string) => s === '' || /^\d+$/.test(s);
  return (
    <Panel title="Plan and limits">
      <form
        className="grid max-w-2xl gap-4 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault();
          update.mutate(
            {
              plan,
              limits: {
                max_employees: emp ? Number(emp) : null,
                max_entities: ent ? Number(ent) : null,
                storage_gb: gb ? Number(gb) : null,
              },
            },
            {
              onSuccess: () => toast.success('Limits saved'),
              onError: (err) => toast.error('Could not save', errorMessage(err)),
            },
          );
        }}
      >
        <Field label="Plan" className="sm:col-span-2">
          <Input value={plan} onChange={(e) => setPlan(e.target.value)} />
        </Field>
        <Field label="Max employees" error={num(emp) ? null : 'Whole number'}>
          <Input inputMode="numeric" value={emp} onChange={(e) => setEmp(e.target.value)} />
        </Field>
        <Field label="Max entities" error={num(ent) ? null : 'Whole number'}>
          <Input inputMode="numeric" value={ent} onChange={(e) => setEnt(e.target.value)} />
        </Field>
        <Field label="Storage (GB)" error={num(gb) ? null : 'Whole number'}>
          <Input inputMode="numeric" value={gb} onChange={(e) => setGb(e.target.value)} />
        </Field>
        <div className="sm:col-span-2">
          <Button
            type="submit"
            loading={update.isPending}
            disabled={!num(emp) || !num(ent) || !num(gb) || !plan}
          >
            Save limits
          </Button>
        </div>
      </form>
    </Panel>
  );
}

function Modules({ t }: { t: PlatformTenant }) {
  const toast = useToast();
  const update = useUpdateTenant(t.id);
  const [mods, setMods] = useState<string[]>(t.modules);
  const [imp, setImp] = useState(Boolean(t.impersonation_allowed));
  return (
    <Panel title="Modules" description="Turn modules on or off for this tenant.">
      <div className="grid max-w-2xl gap-3 sm:grid-cols-2">
        {PLATFORM_MODULES.map((m) => (
          <Checkbox
            key={m.key}
            label={m.label}
            checked={mods.includes(m.key)}
            onChange={(e) =>
              setMods((l) => (e.target.checked ? [...l, m.key] : l.filter((x) => x !== m.key)))
            }
          />
        ))}
      </div>
      <div className="mt-5 flex items-center gap-3 border-t border-line pt-5">
        <Switch checked={imp} onChange={setImp} label="Allow read-only support impersonation" />
        <span className="text-sm font-semibold">Allow read-only support impersonation</span>
      </div>
      <div className="mt-5">
        <Button
          loading={update.isPending}
          onClick={() =>
            update.mutate(
              { modules: mods, impersonation_allowed: imp },
              {
                onSuccess: () => toast.success('Modules saved'),
                onError: (err) => toast.error('Could not save', errorMessage(err)),
              },
            )
          }
        >
          Save modules
        </Button>
      </div>
    </Panel>
  );
}

function Usage({ id }: { id: string }) {
  const q = useTenantUsage(id);
  if (q.isLoading) return <SkeletonRows rows={3} />;
  if (q.isError || !q.data)
    return (
      <Card>
        <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
      </Card>
    );
  const u = q.data;
  return (
    <div className="space-y-5">
      <KpiGrid>
        <Kpi label="Employees" value={formatNumber(u.employees)} />
        <Kpi label="Active users" value={formatNumber(u.active_users)} sub="last 30 days" />
        <Kpi label="Storage" value={formatBytes(u.storage_bytes)} />
        <Kpi
          label="Last activity"
          value={
            <span className="text-xl">
              {u.last_activity_at ? formatRelative(u.last_activity_at) : 'Never'}
            </span>
          }
        />
      </KpiGrid>
      {u.logins_30d && u.logins_30d.length > 1 ? (
        <Panel title="Sign-ins, last 30 days">
          <AreaChart
            values={u.logins_30d}
            labels={u.logins_30d.map((_, i) => (i % 5 === 0 ? `D${i + 1}` : ''))}
            lo={0}
            label="Sign-ins per day"
          />
        </Panel>
      ) : null}
      <Progress label="Seat usage" value={u.active_users} max={Math.max(u.employees, 1)} />
    </div>
  );
}

function Activity({ t }: { t: PlatformTenant }) {
  const q = useAudit({ tenant: t.id, limit: 25 });
  if (q.isLoading) return <SkeletonRows rows={4} />;
  if (q.isError)
    return (
      <Card>
        <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
      </Card>
    );
  const rows = q.data?.data ?? [];
  return (
    <Panel
      title="Platform activity on this tenant"
      description="Every platform action is recorded and visible to the tenant."
      padded={false}
    >
      <div className="p-6 pt-0">
        <Table caption="Activity" minWidth={620}>
          <THead>
            <tr>
              <Th>When</Th>
              <Th>Actor</Th>
              <Th>Action</Th>
              <Th>Result</Th>
            </tr>
          </THead>
          <TBody>
            {rows.length === 0 ? (
              <tr>
                <td colSpan={4} className="px-4 py-8 text-center text-muted">
                  No activity recorded.
                </td>
              </tr>
            ) : (
              rows.map((e) => (
                <Tr key={e.id}>
                  <Td className="whitespace-nowrap text-muted">{formatDateTime(e.at)}</Td>
                  <Td className="font-semibold">{e.actor}</Td>
                  <Td className="font-mono text-xs">{e.action}</Td>
                  <Td>
                    <Chip kind={e.result === 'success' || !e.result ? 'good' : 'bad'}>
                      {e.result ?? 'success'}
                    </Chip>
                  </Td>
                </Tr>
              ))
            )}
          </TBody>
        </Table>
      </div>
    </Panel>
  );
}

function TenantActions({ tenant: t }: { tenant: PlatformTenant }) {
  const toast = useToast();
  const act = useTenantAction(t.id);
  const imp = useImpersonate(t.id);
  const [dialog, setDialog] = useState<null | 'suspend' | 'delete' | 'impersonate'>(null);
  const [reason, setReason] = useState('');
  const [minutes, setMinutes] = useState('15');
  const [confirmSlug, setConfirmSlug] = useState('');
  const [days, setDays] = useState('30');
  const [granted, setGranted] = useState<{ expires_at: string; url?: string | null } | null>(null);

  const close = () => {
    setDialog(null);
    setReason('');
    setConfirmSlug('');
    setGranted(null);
  };
  const run = (
    action: 'suspend' | 'reactivate' | 'schedule-deletion' | 'cancel-deletion',
    body?: Record<string, unknown>,
    ok?: string,
  ) =>
    act.mutate(
      { action, body },
      {
        onSuccess: () => {
          toast.success(ok ?? 'Done');
          close();
        },
        onError: (e) => toast.error('Action failed', errorMessage(e)),
      },
    );

  const mins = Number(minutes);
  const minsOk = Number.isInteger(mins) && mins >= 1 && mins <= 30;
  return (
    <>
      {t.status === 'suspended' ? (
        <Button
          variant="outline"
          icon="refresh"
          loading={act.isPending}
          onClick={() => run('reactivate', undefined, 'Tenant reactivated')}
        >
          Reactivate
        </Button>
      ) : t.status === 'pending_deletion' ? (
        <Button
          variant="outline"
          loading={act.isPending}
          onClick={() => run('cancel-deletion', undefined, 'Deletion cancelled')}
        >
          Cancel deletion
        </Button>
      ) : (
        <Button variant="outline" icon="pause" onClick={() => setDialog('suspend')}>
          Suspend
        </Button>
      )}
      <Button
        variant="outline"
        icon="eye"
        onClick={() => setDialog('impersonate')}
        disabled={!t.impersonation_allowed || t.status !== 'active'}
        title={t.impersonation_allowed ? undefined : 'The tenant has not allowed impersonation'}
      >
        Request impersonation
      </Button>
      {t.status !== 'pending_deletion' ? (
        <Button variant="danger" icon="trash" onClick={() => setDialog('delete')}>
          Schedule deletion
        </Button>
      ) : null}

      <Modal
        open={dialog === 'suspend'}
        onClose={close}
        title={`Suspend ${t.name}?`}
        description="Users are signed out and cannot sign in until you reactivate. Data is kept."
        footer={
          <>
            <Button variant="outline" onClick={close}>
              Cancel
            </Button>
            <Button
              variant="danger"
              loading={act.isPending}
              disabled={reason.trim().length < 5}
              onClick={() => run('suspend', { reason: reason.trim() }, 'Tenant suspended')}
            >
              Suspend tenant
            </Button>
          </>
        }
      >
        <Field label="Reason" required hint="Recorded in the platform audit log.">
          <Textarea value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </Modal>

      <Modal
        open={dialog === 'delete'}
        onClose={close}
        title={`Schedule deletion of ${t.name}`}
        description="All tenant data is permanently deleted after the grace period. You can cancel until then."
        footer={
          <>
            <Button variant="outline" onClick={close}>
              Keep tenant
            </Button>
            <Button
              variant="danger"
              loading={act.isPending}
              disabled={confirmSlug !== t.slug || !/^\d+$/.test(days) || Number(days) < 7}
              onClick={() =>
                run(
                  'schedule-deletion',
                  { days: Number(days), reason: reason.trim() || undefined },
                  'Deletion scheduled',
                )
              }
            >
              Schedule deletion
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label="Grace period (days)" hint="At least 7 days">
            <Input inputMode="numeric" value={days} onChange={(e) => setDays(e.target.value)} />
          </Field>
          <Field label="Reason">
            <Textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={2} />
          </Field>
          <Field
            label={
              <>
                Type <span className="font-mono">{t.slug}</span> to confirm
              </>
            }
            required
          >
            <Input
              value={confirmSlug}
              onChange={(e) => setConfirmSlug(e.target.value)}
              className="font-mono"
              autoComplete="off"
            />
          </Field>
        </div>
      </Modal>

      <Modal
        open={dialog === 'impersonate'}
        onClose={close}
        title="Request read-only impersonation"
        description="You see the tenant admin console read-only. The session is time-boxed, fully audited and the tenant is notified."
        footer={
          granted ? (
            <Button onClick={close}>Close</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button
                loading={imp.isPending}
                disabled={reason.trim().length < 10 || !minsOk}
                onClick={() =>
                  imp.mutate(
                    { reason: reason.trim(), minutes: mins },
                    {
                      onSuccess: (r) => setGranted({ expires_at: r.expires_at, url: r.url }),
                      onError: (e) => toast.error('Request failed', errorMessage(e)),
                    },
                  )
                }
              >
                Start session
              </Button>
            </>
          )
        }
      >
        {granted ? (
          <div className="space-y-3 text-sm">
            <p className="rounded-ctl bg-good-bg px-3.5 py-3 font-semibold text-good">
              Session ready until {formatDateTime(granted.expires_at)}.
            </p>
            {granted.url && granted.url.startsWith('/') ? (
              <Link href={granted.url} className="font-bold text-royal hover:underline">
                Open the tenant console
              </Link>
            ) : null}
          </div>
        ) : (
          <div className="space-y-4">
            <Field label="Reason" required hint="At least 10 characters. Shown to the tenant.">
              <Textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={3} />
            </Field>
            <Field label="Duration (minutes)" required error={minsOk ? null : 'Between 1 and 30'}>
              <Select value={minutes} onChange={(e) => setMinutes(e.target.value)}>
                {['5', '10', '15', '20', '30'].map((m) => (
                  <option key={m}>{m}</option>
                ))}
              </Select>
            </Field>
          </div>
        )}
      </Modal>
    </>
  );
}
