'use client';

import Link from 'next/link';
import { useMemo, useState } from 'react';
import {
  Button,
  Card,
  Chip,
  Kpi,
  KpiGrid,
  PageHeader,
  Panel,
  Skeleton,
  ErrorState,
  useToast,
} from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { ApiError, errorMessage } from '@/lib/errors';
import { formatRelative } from '@/lib/format';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { ConfirmDialog, FormModal, TextField, apiErrors, type Errors } from '@/components/admin/ops/forms';
import {
  PROVIDERS,
  appStatusMap,
  isLinked,
  isSimulated,
  needsAttention,
  useAppMutations,
  useApps,
  type App,
  type ProviderMeta,
} from '@/features/integrations';
import { CoveragePanel } from './CoveragePanel';
import { IntegrationsNav } from './IntegrationsNav';

function ConnectDialog({ meta, onClose }: { meta: ProviderMeta | null; onClose: () => void }) {
  const { connect } = useAppMutations();
  const toast = useToast();
  const [token, setToken] = useState('');
  const [cfg, setCfg] = useState<Record<string, string>>({});
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    // Secrets never outlive the dialog.
    setToken('');
    setCfg({});
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    if (!meta) return;
    const errs: Errors = {};
    if (!token.trim()) errs.token = `Enter the ${meta.tokenLabel.toLowerCase()}`;
    for (const c of meta.config) {
      const v = (cfg[c.key] ?? '').trim();
      if (c.url && v && !/^https:\/\/[^\s/]+\.[^\s/]+/.test(v)) errs[c.key] = 'Use a full https:// address';
    }
    setErrors(errs);
    if (Object.keys(errs).length) return;
    const config = Object.fromEntries(
      Object.entries(cfg)
        .map(([k, v]) => [k, v.trim()])
        .filter(([, v]) => v),
    );
    connect.mutate(
      { provider: meta.id, token: token.trim(), config },
      {
        onSuccess: () => {
          toast.success(
            `${meta.name} connected`,
            'Credentials are stored encrypted and cannot be viewed again.',
          );
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setErrors(a.fields);
          setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="connect"
      title={`Connect ${meta?.name ?? ''}`}
      description="Credentials are write-only. They are stored encrypted and never shown again."
      open={meta !== null}
      onClose={close}
      onSubmit={submit}
      submitLabel="Connect and test"
      loading={connect.isPending}
      formError={formError}
    >
      <TextField
        name="token"
        label={meta?.tokenLabel ?? 'Token'}
        type="password"
        autoComplete="new-password"
        required
        value={token}
        onChange={setToken}
        error={errors.token}
        hint="Paste the secret. It is masked while you type."
      />
      {meta?.config.map((c) => (
        <TextField
          key={c.key}
          name={c.key}
          label={c.label}
          placeholder={c.placeholder}
          value={cfg[c.key] ?? ''}
          onChange={(v) => setCfg({ ...cfg, [c.key]: v })}
          error={errors[c.key]}
        />
      ))}
    </FormModal>
  );
}

function AppCard({
  meta,
  app,
  onConnect,
  onDisconnect,
}: {
  meta: ProviderMeta;
  app: App | undefined;
  onConnect: () => void;
  onDisconnect: () => void;
}) {
  const { test } = useAppMutations();
  const toast = useToast();
  const status = app?.status ?? 'disconnected';
  const linked = app ? isLinked(app) : false;
  const sim = app ? isSimulated(app) : false;
  function runTest() {
    test.mutate(meta.id, {
      onSuccess: (r) =>
        r && r.ok === false
          ? toast.error(`${meta.name} test failed`, r.message ?? 'The connection could not be verified.')
          : toast.success(`${meta.name} is reachable`, r?.message ?? undefined),
      onError: (e) => toast.error(`${meta.name} test failed`, errorMessage(e)),
    });
  }
  return (
    <li
      data-testid={`app-card-${meta.id}`}
      className="flex flex-col gap-3 rounded-card border border-line bg-white p-4 shadow-card"
    >
      <div className="flex items-start gap-3">
        <span
          aria-hidden="true"
          className="flex h-10 w-10 flex-none items-center justify-center rounded-xl bg-tint text-sm font-extrabold text-royal"
        >
          {meta.letter}
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="truncate text-[15px] font-extrabold">{meta.name}</h3>
          <p className="text-xs text-muted">{meta.description}</p>
        </div>
        <div className="flex flex-col items-end gap-1">
          <StatusChip thing="app" status={status} map={appStatusMap} />
          {sim ? (
            <span data-testid="badge-simulated">
              <Chip kind="yellow">Simulated</Chip>
            </span>
          ) : null}
        </div>
      </div>
      <p className="text-xs text-muted">
        {linked
          ? app?.last_sync_at
            ? `Last sync ${formatRelative(app.last_sync_at)}`
            : 'Not synced yet'
          : 'Not connected to your workspace'}
        {app?.failures ? ` · ${app.failures} failures` : ''}
      </p>
      <p className="flex flex-wrap gap-1.5 text-[11px] font-bold text-muted" aria-label="Lifecycle events">
        {['Joiner', 'Mover', 'Leaver'].map((x) => (
          <span key={x} className="rounded-full bg-soft px-2 py-0.5">
            {x}
          </span>
        ))}
      </p>
      <Can permission="integrations:manage">
        <div className="mt-auto flex flex-wrap gap-2">
          {!linked || (app && needsAttention(app)) ? (
            <Button
              size="sm"
              variant={linked ? 'outline' : 'primary'}
              data-testid="btn-connect"
              aria-label={`${linked ? 'Re-authorise' : 'Connect'} ${meta.name}`}
              onClick={onConnect}
            >
              {linked ? 'Re-authorise' : 'Connect'}
            </Button>
          ) : null}
          {linked ? (
            <>
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-test"
                aria-label={`Test ${meta.name}`}
                loading={test.isPending && test.variables === meta.id}
                onClick={runTest}
              >
                Test connection
              </Button>
              <Button
                size="sm"
                variant="ghost"
                data-testid="btn-disconnect"
                aria-label={`Disconnect ${meta.name}`}
                onClick={onDisconnect}
              >
                Disconnect
              </Button>
            </>
          ) : null}
        </div>
      </Can>
    </li>
  );
}

export function AppsView() {
  const q = useApps();
  const { disconnect } = useAppMutations();
  const toast = useToast();
  const [connecting, setConnecting] = useState<ProviderMeta | null>(null);
  const [leaving, setLeaving] = useState<ProviderMeta | null>(null);
  const [err, setErr] = useState('');

  const cards = useMemo(() => {
    const apps = q.data?.data ?? [];
    const known = PROVIDERS.map((p) => ({ meta: p, app: apps.find((a) => a.provider === p.id) }));
    const extra = apps
      .filter((a) => !PROVIDERS.some((p) => p.id === a.provider))
      .map((a) => ({
        meta: {
          id: a.provider,
          name: a.name ?? a.provider,
          description: 'Custom integration',
          letter: (a.name ?? a.provider).charAt(0).toUpperCase(),
          config: [],
          tokenLabel: 'Token',
        } as ProviderMeta,
        app: a,
      }));
    return [...known, ...extra];
  }, [q.data]);

  const linked = cards.filter((c) => c.app && isLinked(c.app)).length;
  const attention = cards.filter((c) => c.app && needsAttention(c.app));
  const failures = q.data?.summary?.failures ?? cards.reduce((n, c) => n + (c.app?.failures ?? 0), 0);

  return (
    <div data-testid="page-admin-integrations" className="space-y-6">
      <PageHeader
        title="Integrations"
        description="Create and remove accounts automatically as people join, move and leave."
      />
      <IntegrationsNav />
      {q.isPending ? (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3" role="status" aria-label="Loading">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-40" />
          ))}
        </div>
      ) : q.isError ? (
        <ErrorState
          message={errorMessage(q.error)}
          requestId={q.error instanceof ApiError ? q.error.requestId : undefined}
          onRetry={() => void q.refetch()}
        />
      ) : (
        <>
          <KpiGrid>
            <Kpi
              label="Connected apps"
              value={`${linked} of ${cards.length}`}
              sub={attention.length ? `${attention.length} need attention` : undefined}
            />
            <Kpi label="Accounts managed" value={q.data.summary?.accounts_managed?.toLocaleString() ?? '-'} />
            <Kpi label="Provisioned this month" value={q.data.summary?.provisioned_this_month ?? '-'} />
            <Kpi label="Failures" value={failures} sub={failures ? 'needs attention' : undefined} />
          </KpiGrid>
          {attention.length > 0 ? (
            <div
              role="alert"
              className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-cream px-4 py-3 text-sm font-semibold"
            >
              <span>
                {attention.length} {attention.length === 1 ? 'app needs' : 'apps need'} attention:{' '}
                {attention.map((c) => c.meta.name).join(', ')}.
              </span>
              <Link href="/admin/integrations/activity" className="font-extrabold text-royal underline">
                View activity
              </Link>
            </div>
          ) : null}
          <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3" aria-label="Apps">
            {cards.map((c) => (
              <AppCard
                key={c.meta.id}
                meta={c.meta}
                app={c.app}
                onConnect={() => setConnecting(c.meta)}
                onDisconnect={() => setLeaving(c.meta)}
              />
            ))}
          </ul>
          <CoveragePanel />
          <Panel
            title="Lifecycle rules"
            description="Job-driven and idempotent. Every action is written to the activity log."
          >
            <Card padded={false} className="overflow-hidden">
              <table className="w-full text-sm">
                <caption className="sr-only">Lifecycle rules</caption>
                <thead>
                  <tr className="bg-page text-left text-xs font-bold text-muted">
                    <th scope="col" className="px-4 py-2.5">
                      Event
                    </th>
                    <th scope="col" className="px-4 py-2.5">
                      What happens
                    </th>
                    <th scope="col" className="px-4 py-2.5">
                      When
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {[
                    [
                      'Joiner',
                      'Create accounts from the role’s access pack, suspended',
                      '3 days before start',
                    ],
                    ['Joiner', 'Activate accounts, send welcome message', 'Start date, 08:00'],
                    ['Mover', 'Add new pack, remove old pack after 14 days', 'Effective date of change'],
                    ['Leaver', 'Suspend, sign out, transfer data', 'Last day, 17:00'],
                    ['Leaver', 'Delete accounts and licences', '90 days after exit'],
                  ].map((r, i) => (
                    <tr key={i} className="border-t border-soft">
                      <td className="px-4 py-2.5 font-bold">{r[0]}</td>
                      <td className="px-4 py-2.5">{r[1]}</td>
                      <td className="px-4 py-2.5 text-muted">{r[2]}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          </Panel>
        </>
      )}
      <ConnectDialog meta={connecting} onClose={() => setConnecting(null)} />
      <ConfirmDialog
        open={leaving !== null}
        title={`Disconnect ${leaving?.name ?? ''}?`}
        body="New joiners will no longer get accounts here and leavers will not be removed automatically. Existing accounts stay as they are."
        confirmLabel="Disconnect"
        loading={disconnect.isPending}
        error={err}
        onClose={() => {
          setLeaving(null);
          setErr('');
        }}
        onConfirm={() =>
          leaving &&
          disconnect.mutate(leaving.id, {
            onSuccess: () => {
              toast.success(`${leaving.name} disconnected`);
              setLeaving(null);
            },
            onError: (e) => setErr(errorMessage(e)),
          })
        }
      />
    </div>
  );
}
