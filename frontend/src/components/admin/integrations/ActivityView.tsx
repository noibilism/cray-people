'use client';

import { useMemo, useState } from 'react';
import { Button, Card, FilterBar, LoadMore, PageHeader, Panel, Select, useToast } from '@/components/ui';
import { useDebounced } from '@/components/ui/FilterBar';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatDateTime } from '@/lib/format';
import { downloadCsv } from '@/features/ops/http';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { SearchBox } from '@/components/admin/ops/SearchBox';
import { FormModal, SelectField, TextField, apiErrors, type Errors } from '@/components/admin/ops/forms';
import {
  PROVIDERS,
  activityStatusMap,
  providerName,
  useActivity,
  useManualTaskMutations,
  useManualTasks,
  useRetry,
  type Activity,
  type ManualTask,
} from '@/features/integrations';
import { IntegrationsNav } from './IntegrationsNav';

function ManualTasks() {
  const q = useManualTasks();
  const { create, complete } = useManualTaskMutations();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [v, setV] = useState({ title: '', provider: PROVIDERS[0]?.id ?? '', due: '' });
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setOpen(false);
    setErrors({});
    setFormError('');
    setV({ title: '', provider: PROVIDERS[0]?.id ?? '', due: '' });
  }
  const columns: GridColumn<ManualTask>[] = [
    { key: 'title', header: 'Task', cell: (t) => <span className="font-bold">{t.title}</span> },
    { key: 'app', header: 'App', cell: (t) => providerName(t.provider ?? t.app ?? '') },
    { key: 'person', header: 'Person', cell: (t) => t.person ?? '-' },
    { key: 'due', header: 'Due', cell: (t) => formatDate(t.due_date) },
    {
      key: 'status',
      header: 'Status',
      cell: (t) => (
        <StatusChip
          thing="manual-task"
          status={t.status}
          map={{
            open: { label: 'Open', kind: 'warn' },
            done: { label: 'Done', kind: 'good' },
            completed: { label: 'Done', kind: 'good' },
          }}
        />
      ),
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (t) =>
        t.status === 'open' ? (
          <Can permission="integrations:manage">
            <Button
              size="sm"
              variant="outline"
              data-testid="btn-complete"
              aria-label={`Mark ${t.title} done`}
              loading={complete.isPending && complete.variables === t.id}
              onClick={() =>
                complete.mutate(t.id, {
                  onSuccess: () => toast.success('Task completed', t.title),
                  onError: (e) => toast.error('Could not complete the task', errorMessage(e)),
                })
              }
            >
              Mark done
            </Button>
          </Can>
        ) : null,
    },
  ];
  return (
    <Panel
      title="Manual tasks"
      description="Apps without an API need a person to act."
      actions={
        <Can permission="integrations:manage">
          <Button
            size="sm"
            variant="outline"
            icon="plus"
            data-testid="btn-new-manual-task"
            onClick={() => setOpen(true)}
          >
            New task
          </Button>
        </Can>
      }
    >
      <QueryBoundary
        query={q}
        rows={2}
        isEmpty={(d) => d.length === 0}
        empty={{ title: 'No manual tasks', icon: 'check' }}
      >
        {(rows) => (
          <DataGrid
            name="manual-tasks"
            caption="Manual tasks"
            columns={columns}
            rows={rows}
            rowKey={(r) => r.id}
            minWidth={640}
          />
        )}
      </QueryBoundary>
      <FormModal
        name="manual-task"
        title="New manual task"
        open={open}
        onClose={close}
        loading={create.isPending}
        formError={formError}
        submitLabel="Create task"
        onSubmit={() => {
          if (!v.title.trim()) return setErrors({ title: 'Describe the task' });
          create.mutate(
            { title: v.title.trim(), provider: v.provider, due_date: v.due || null },
            {
              onSuccess: () => {
                toast.success('Task created', v.title.trim());
                close();
              },
              onError: (e) => {
                const a = apiErrors(e);
                setErrors(a.fields);
                setFormError(a.form);
              },
            },
          );
        }}
      >
        <TextField
          name="title"
          label="Task"
          required
          value={v.title}
          onChange={(title) => setV({ ...v, title })}
          error={errors.title}
        />
        <SelectField
          name="provider"
          label="App"
          value={v.provider}
          onChange={(provider) => setV({ ...v, provider })}
          options={PROVIDERS.map((p) => ({ value: p.id, label: p.name }))}
        />
        <TextField
          name="due"
          label="Due date"
          type="date"
          value={v.due}
          onChange={(due) => setV({ ...v, due })}
        />
      </FormModal>
    </Panel>
  );
}

export function ActivityView() {
  const [q, setQ] = useState('');
  const [status, setStatus] = useState('');
  const [app, setApp] = useState('');
  const [days, setDays] = useState('30');
  const dq = useDebounced(q, 300);
  const res = useActivity({ q: dq, status, app, days });
  const retry = useRetry();
  const toast = useToast();
  const rows = useMemo(() => res.data?.pages.flatMap((p) => p.data) ?? [], [res.data]);

  const columns: GridColumn<Activity>[] = [
    {
      key: 'when',
      header: 'When',
      cell: (a) => <span className="whitespace-nowrap">{formatDateTime(a.at)}</span>,
    },
    {
      key: 'person',
      header: 'Person',
      cell: (a) => <span className="font-bold">{a.person ?? 'System'}</span>,
    },
    { key: 'app', header: 'App', cell: (a) => providerName(a.provider ?? a.app ?? '') },
    { key: 'action', header: 'Action', cell: (a) => a.detail ?? a.action ?? '-' },
    {
      key: 'status',
      header: 'Status',
      cell: (a) => <StatusChip thing="activity" status={a.status} map={activityStatusMap} />,
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (a) =>
        a.status === 'failed' ? (
          <Can permission="integrations:manage">
            <Button
              size="sm"
              variant="outline"
              data-testid="btn-retry"
              aria-label={`Retry ${a.action ?? 'action'} for ${a.person ?? 'system'}`}
              loading={retry.isPending && retry.variables === a.id}
              onClick={() =>
                retry.mutate(a.id, {
                  onSuccess: () => toast.success('Retry queued'),
                  onError: (e) => toast.error('Could not retry', errorMessage(e)),
                })
              }
            >
              Retry
            </Button>
          </Can>
        ) : null,
    },
  ];

  return (
    <div data-testid="page-admin-integrations-activity" className="space-y-6">
      <PageHeader
        title="Provisioning activity"
        description="Every account created, changed or removed, with who triggered it."
        actions={
          <Button
            variant="outline"
            icon="dl"
            data-testid="btn-export"
            disabled={rows.length === 0}
            onClick={() =>
              downloadCsv(
                'provisioning-activity.csv',
                ['When', 'Person', 'App', 'Action', 'Status'],
                rows.map((r) => [
                  r.at,
                  r.person,
                  providerName(r.provider ?? r.app ?? ''),
                  r.detail ?? r.action,
                  r.status,
                ]),
              )
            }
          >
            Export loaded rows
          </Button>
        }
      />
      <IntegrationsNav />
      <Card>
        <FilterBar className="mb-4">
          <SearchBox name="activity" value={q} onChange={setQ} placeholder="Search person or action" />
          <Select
            data-testid="filter-status"
            aria-label="Filter by status"
            className="w-48"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
          >
            <option value="">Any status</option>
            <option value="done">Done</option>
            <option value="failed">Failed</option>
            <option value="awaiting_approval">Awaiting approval</option>
            <option value="manual">Manual</option>
            <option value="queued">Queued</option>
          </Select>
          <Select
            data-testid="filter-app"
            aria-label="Filter by app"
            className="w-52"
            value={app}
            onChange={(e) => setApp(e.target.value)}
          >
            <option value="">Any app</option>
            {PROVIDERS.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
          <Select
            data-testid="filter-period"
            aria-label="Period"
            className="w-40"
            value={days}
            onChange={(e) => setDays(e.target.value)}
          >
            <option value="7">Last 7 days</option>
            <option value="30">Last 30 days</option>
            <option value="90">Last 90 days</option>
            <option value="">All time</option>
          </Select>
        </FilterBar>
        <QueryBoundary
          query={res}
          isEmpty={(d) => d.pages.every((p) => p.data.length === 0)}
          empty={{
            title: 'No activity matches',
            description: 'Try a wider period or clear the filters.',
            icon: 'link',
          }}
        >
          {() => (
            <>
              <DataGrid
                name="activity"
                caption="Provisioning activity"
                columns={columns}
                rows={rows}
                rowKey={(r) => r.id}
                minWidth={820}
              />
              <LoadMore
                hasMore={Boolean(res.hasNextPage)}
                loading={res.isFetchingNextPage}
                onLoad={() => void res.fetchNextPage()}
              />
            </>
          )}
        </QueryBoundary>
      </Card>
      <ManualTasks />
    </div>
  );
}
