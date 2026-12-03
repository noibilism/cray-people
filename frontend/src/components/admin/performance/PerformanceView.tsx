'use client';

import { useState } from 'react';
import { Button, Card, Kpi, KpiGrid, Panel, Progress } from '@/components/ui';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { HBars } from '@/components/charts';
import { PageHeader } from '@/components/ui';
import { TabBar, TabPanel } from '@/components/admin/ops/TabBar';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import {
  ConfirmDialog,
  FormModal,
  TextField,
  zodErrors,
  apiErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import { Can } from '@/lib/auth/context';
import { useToast } from '@/components/ui';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import {
  cycleStatusMap,
  useCalibration,
  useCompletion,
  useCycleMutations,
  useCycles,
  type Cycle,
} from '@/features/performance';
import { CalibrationGrid } from './CalibrationGrid';
import { z } from 'zod';

const cycleForm = z
  .object({
    name: z.string().trim().min(1, 'Enter a cycle name').max(120),
    start: z.string().min(1, 'Pick a start date'),
    end: z.string().min(1, 'Pick an end date'),
  })
  .refine((v) => !v.start || !v.end || v.end > v.start, {
    path: ['end'],
    message: 'End must be after the start',
  });

function NewCycleDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { create } = useCycleMutations();
  const toast = useToast();
  const [v, setV] = useState({ name: '', start: '', end: '' });
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setV({ name: '', start: '', end: '' });
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    const r = cycleForm.safeParse(v);
    if (!r.success) return setErrors(zodErrors(r.error));
    setErrors({});
    create.mutate(
      { name: r.data.name, start_date: r.data.start, end_date: r.data.end },
      {
        onSuccess: () => {
          toast.success('Cycle created', r.data.name);
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setErrors({
            ...a.fields,
            ...(a.fields.start_date ? { start: a.fields.start_date } : {}),
            ...(a.fields.end_date ? { end: a.fields.end_date } : {}),
          });
          setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="cycle"
      title="New review cycle"
      description="Self and manager reviews open when you open the cycle."
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel="Create cycle"
      loading={create.isPending}
      formError={formError}
    >
      <TextField
        name="name"
        label="Cycle name"
        required
        value={v.name}
        onChange={(name) => setV({ ...v, name })}
        error={errors.name}
        placeholder="H1 2027"
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          name="start"
          label="Starts"
          type="date"
          required
          value={v.start}
          onChange={(start) => setV({ ...v, start })}
          error={errors.start}
        />
        <TextField
          name="end"
          label="Ends"
          type="date"
          required
          value={v.end}
          onChange={(end) => setV({ ...v, end })}
          error={errors.end}
        />
      </div>
    </FormModal>
  );
}

function CyclesTab() {
  const q = useCycles();
  const { transition } = useCycleMutations();
  const toast = useToast();
  const [closing, setClosing] = useState<Cycle | null>(null);
  const [err, setErr] = useState('');

  const columns: GridColumn<Cycle>[] = [
    { key: 'name', header: 'Cycle', cell: (c) => <span className="font-bold">{c.name}</span> },
    {
      key: 'dates',
      header: 'Dates',
      cell: (c) => `${formatDate(c.start_date)} to ${formatDate(c.end_date)}`,
    },
    {
      key: 'status',
      header: 'Status',
      cell: (c) => <StatusChip thing="cycle" status={c.status} map={cycleStatusMap} />,
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (c) => (
        <Can permission="performance:manage">
          {c.status === 'draft' ? (
            <Button
              size="sm"
              variant="outline"
              data-testid="btn-open"
              loading={transition.isPending && transition.variables?.id === c.id}
              onClick={() =>
                transition.mutate(
                  { id: c.id, action: 'open' },
                  {
                    onSuccess: () => toast.success('Cycle opened', c.name),
                    onError: (e) => toast.error('Could not open the cycle', errorMessage(e)),
                  },
                )
              }
            >
              Open
            </Button>
          ) : c.status === 'open' || c.status === 'active' ? (
            <Button size="sm" variant="outline" data-testid="btn-close" onClick={() => setClosing(c)}>
              Close
            </Button>
          ) : null}
        </Can>
      ),
    },
  ];

  return (
    <>
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'No review cycles yet',
          description: 'Create a cycle to start self and manager reviews.',
          icon: 'star',
        }}
      >
        {(rows) => (
          <DataGrid
            name="cycles"
            caption="Review cycles"
            columns={columns}
            rows={rows}
            rowKey={(r) => r.id}
            minWidth={560}
          />
        )}
      </QueryBoundary>
      <ConfirmDialog
        open={closing !== null}
        title="Close this cycle?"
        body={<>Closing {closing?.name} locks reviews and ratings. This cannot be undone.</>}
        confirmLabel="Close cycle"
        loading={transition.isPending}
        error={err}
        onClose={() => {
          setClosing(null);
          setErr('');
        }}
        onConfirm={() =>
          closing &&
          transition.mutate(
            { id: closing.id, action: 'close' },
            {
              onSuccess: () => {
                toast.success('Cycle closed', closing.name);
                setClosing(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          )
        }
      />
    </>
  );
}

function CompletionTab() {
  const q = useCompletion();
  return (
    <QueryBoundary query={q} rows={4}>
      {(c) => (
        <div className="space-y-6">
          <KpiGrid>
            <Kpi
              label="Self reviews done"
              value={`${Math.round(c.self_review_pct ?? 0)}%`}
              sub={c.self_review_due ? `due ${formatDate(c.self_review_due)}` : undefined}
            />
            <Kpi
              label="Manager reviews"
              value={`${Math.round(c.manager_review_pct ?? 0)}%`}
              sub={c.manager_review_open ? `open ${formatDate(c.manager_review_open)}` : undefined}
            />
            <Kpi
              label="Goals set"
              value={`${Math.round(c.goals_pct ?? 0)}%`}
              sub={c.goals_count != null ? `${c.goals_count.toLocaleString()} goals` : undefined}
            />
            <Kpi label="Feedback given" value={c.feedback_count ?? 0} sub="this quarter" />
          </KpiGrid>
          <Panel title={`${c.cycle_name ?? 'Current cycle'} completion by department`}>
            <div data-testid="completion-chart">
              {c.by_department.length === 0 ? (
                <p className="py-6 text-center text-sm text-muted">No department data for this cycle yet.</p>
              ) : (
                <>
                  <HBars
                    label="Review completion by department"
                    max={100}
                    rows={c.by_department.map((d) => ({
                      name: d.department,
                      value: Math.round(d.pct),
                      color: d.pct < 50 ? '#F76C6C' : undefined,
                    }))}
                  />
                  <ul className="sr-only">
                    {c.by_department.map((d) => (
                      <li key={d.department}>
                        {d.department}: {Math.round(d.pct)}%
                      </li>
                    ))}
                  </ul>
                </>
              )}
              <Progress
                className="mt-4"
                label="Overall manager review completion"
                value={c.manager_review_pct ?? 0}
              />
            </div>
          </Panel>
        </div>
      )}
    </QueryBoundary>
  );
}

function CalibrationTab() {
  const q = useCalibration();
  return (
    <QueryBoundary
      query={q}
      isEmpty={(d) => d.data.length === 0}
      empty={{
        title: 'Nothing to calibrate yet',
        description: 'Ratings appear once managers submit reviews.',
        icon: 'star',
      }}
    >
      {(d) => <CalibrationGrid items={d.data} targets={d.targets ?? undefined} />}
    </QueryBoundary>
  );
}

export function PerformanceView() {
  const [tab, setTab] = useState('cycles');
  const [creating, setCreating] = useState(false);
  return (
    <div data-testid="page-admin-performance" className="space-y-6">
      <PageHeader
        title="Performance"
        description="Review cycles, completion and calibration."
        actions={
          <Can permission="performance:manage">
            <Button icon="plus" data-testid="btn-new-cycle" onClick={() => setCreating(true)}>
              New cycle
            </Button>
          </Can>
        }
      />
      <Card padded={false}>
        <div className="px-4 pt-2">
          <TabBar
            idPrefix="perf"
            label="Performance sections"
            active={tab}
            onChange={setTab}
            tabs={[
              { key: 'cycles', label: 'Cycles' },
              { key: 'completion', label: 'Completion' },
              { key: 'calibration', label: 'Calibration' },
            ]}
          />
        </div>
        <div className="p-6">
          <TabPanel idPrefix="perf" name="cycles" active={tab}>
            <CyclesTab />
          </TabPanel>
          <TabPanel idPrefix="perf" name="completion" active={tab}>
            <CompletionTab />
          </TabPanel>
          <TabPanel idPrefix="perf" name="calibration" active={tab}>
            <CalibrationTab />
          </TabPanel>
        </div>
      </Card>
      <NewCycleDialog open={creating} onClose={() => setCreating(false)} />
    </div>
  );
}
