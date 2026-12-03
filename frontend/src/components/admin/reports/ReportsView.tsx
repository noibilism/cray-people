'use client';

import { useMemo, useState } from 'react';
import {
  Button,
  ButtonLink,
  Card,
  Chip,
  FilterChip,
  FilterBar,
  PageHeader,
  Panel,
  useToast,
} from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatDateTime } from '@/lib/format';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { SearchBox } from '@/components/admin/ops/SearchBox';
import { ConfirmDialog } from '@/components/admin/ops/forms';
import {
  useLibrary,
  useRunReport,
  useRuns,
  useScheduleMutations,
  useSchedules,
  type Report,
  type Run,
  type Schedule,
} from '@/features/reports';
import { ReportsNav } from './ReportsNav';
import { RunResult } from './RunResult';
import { ScheduleDialog } from './ScheduleDialog';

function Library({ onRun, running }: { onRun: (r: Report) => void; running: string | null }) {
  const q = useLibrary();
  const [search, setSearch] = useState('');
  const [cat, setCat] = useState('');
  const cats = useMemo(
    () => Array.from(new Set((q.data ?? []).map((r) => r.category).filter(Boolean) as string[])).sort(),
    [q.data],
  );
  const columns: GridColumn<Report>[] = [
    {
      key: 'name',
      header: 'Report',
      cell: (r) => (
        <div>
          <p className="font-bold">{r.name}</p>
          {r.description ? <p className="text-xs text-muted">{r.description}</p> : null}
        </div>
      ),
    },
    { key: 'category', header: 'Category', cell: (r) => r.category ?? '-' },
    {
      key: 'last',
      header: 'Last run',
      cell: (r) => (r.last_run_at ? formatDateTime(r.last_run_at) : 'Never'),
    },
    { key: 'owner', header: 'Owner', cell: (r) => r.owner ?? '-' },
    {
      key: 'formats',
      header: 'Formats',
      cell: (r) => (r.formats.length ? r.formats.map((f) => f.toUpperCase()).join(' · ') : '-'),
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (r) => (
        <Button
          size="sm"
          variant="outline"
          data-testid="btn-run"
          aria-label={`Run ${r.name}`}
          loading={running === r.id}
          onClick={() => onRun(r)}
        >
          Run
        </Button>
      ),
    },
  ];
  return (
    <Panel title="Report library" description={q.data ? `${q.data.length} reports` : undefined}>
      <FilterBar className="mb-4">
        <SearchBox name="reports" value={search} onChange={setSearch} placeholder="Search reports" />
        <FilterChip active={cat === ''} onClick={() => setCat('')}>
          All
        </FilterChip>
        {cats.map((c) => (
          <FilterChip key={c} active={cat === c} onClick={() => setCat(c)}>
            {c}
          </FilterChip>
        ))}
      </FilterBar>
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'No reports yet',
          description: 'Build a report to see it here.',
          icon: 'chart',
          action: <ButtonLink href="/admin/reports/builder">Build report</ButtonLink>,
        }}
      >
        {(all) => {
          const rows = all.filter(
            (r) =>
              (!cat || r.category === cat) &&
              (!search || r.name.toLowerCase().includes(search.toLowerCase())),
          );
          return rows.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted">No reports match your search.</p>
          ) : (
            <DataGrid
              name="report-library"
              caption="Report library"
              columns={columns}
              rows={rows}
              rowKey={(r) => r.id}
              minWidth={760}
            />
          );
        }}
      </QueryBoundary>
    </Panel>
  );
}

function Schedules() {
  const q = useSchedules();
  const { remove } = useScheduleMutations();
  const toast = useToast();
  const [del, setDel] = useState<Schedule | null>(null);
  const [err, setErr] = useState('');
  const columns: GridColumn<Schedule>[] = [
    {
      key: 'name',
      header: 'Report',
      cell: (s) => <span className="font-bold">{s.report_name ?? s.name ?? 'Report'}</span>,
    },
    {
      key: 'when',
      header: 'When',
      cell: (s) =>
        `${s.frequency[0]?.toUpperCase()}${s.frequency.slice(1)}${s.day ? `, ${s.day}` : ''}${s.time ? ` ${s.time}` : ''}`,
    },
    { key: 'to', header: 'Sent to', cell: (s) => s.recipients.join(', ') || '-' },
    { key: 'next', header: 'Next run', cell: (s) => formatDate(s.next_run_at) },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (s) => (
        <Can permission="reports:read">
          <Button
            size="sm"
            variant="ghost"
            data-testid="btn-delete"
            aria-label={`Delete schedule for ${s.report_name ?? s.name ?? 'report'}`}
            onClick={() => setDel(s)}
          >
            Delete
          </Button>
        </Can>
      ),
    },
  ];
  return (
    <Panel title="Scheduled reports">
      <QueryBoundary
        query={q}
        rows={2}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'Nothing scheduled',
          description: 'Schedule a report to send it automatically.',
          icon: 'clock',
        }}
      >
        {(rows) => (
          <DataGrid
            name="schedules"
            caption="Scheduled reports"
            columns={columns}
            rows={rows}
            rowKey={(r) => r.id}
            minWidth={640}
          />
        )}
      </QueryBoundary>
      <ConfirmDialog
        open={del !== null}
        title="Delete this schedule?"
        body="The report stops being sent. Past exports stay in the audit log."
        confirmLabel="Delete schedule"
        loading={remove.isPending}
        error={err}
        onClose={() => {
          setDel(null);
          setErr('');
        }}
        onConfirm={() =>
          del &&
          remove.mutate(del.id, {
            onSuccess: () => {
              toast.success('Schedule deleted');
              setDel(null);
            },
            onError: (e) => setErr(errorMessage(e)),
          })
        }
      />
    </Panel>
  );
}

function RecentExports() {
  const q = useRuns({ poll: true });
  const columns: GridColumn<Run>[] = [
    { key: 'name', header: 'Export', cell: (r) => <span className="font-bold">{r.name}</span> },
    { key: 'who', header: 'Who', cell: (r) => r.actor || '-' },
    { key: 'when', header: 'When', cell: (r) => formatDateTime(r.at) },
    { key: 'format', header: 'Format', cell: (r) => (r.format ? r.format.toUpperCase() : '-') },
    {
      key: 'audit',
      header: 'Audit',
      cell: (r) => (r.sensitive ? <Chip kind="warn">Sensitive</Chip> : <Chip kind="neutral">Logged</Chip>),
    },
  ];
  return (
    <Panel title="Recent exports" description="Every export is written to the audit log.">
      <QueryBoundary
        query={q}
        rows={3}
        isEmpty={(d) => d.length === 0}
        empty={{ title: 'No exports yet', description: 'Run a report to see it here.', icon: 'dl' }}
      >
        {(rows) => (
          <DataGrid
            name="recent-exports"
            caption="Recent exports"
            columns={columns}
            rows={rows}
            rowKey={(r) => r.id || `${r.name}-${r.at}`}
            minWidth={560}
          />
        )}
      </QueryBoundary>
    </Panel>
  );
}

export function ReportsView() {
  const run = useRunReport();
  const toast = useToast();
  const lib = useLibrary();
  const [result, setResult] = useState<{ run: Run; formats: string[] } | null>(null);
  const [scheduling, setScheduling] = useState(false);
  return (
    <div data-testid="page-admin-reports" className="space-y-6">
      <PageHeader
        title="Reports"
        description="Every report in one place. Run it, schedule it, or build your own."
        actions={
          <>
            <Can permission="reports:read">
              <Button
                variant="outline"
                icon="clock"
                data-testid="btn-schedule"
                onClick={() => setScheduling(true)}
              >
                Schedule report
              </Button>
              <ButtonLink href="/admin/reports/builder" icon="plus" data-testid="btn-build-report">
                Build report
              </ButtonLink>
            </Can>
          </>
        }
      />
      <ReportsNav />
      <Card padded={false} className="border-0 bg-transparent p-0 shadow-none">
        <div className="space-y-6">
          {result ? <RunResult run={result.run} formats={result.formats} /> : null}
          <Library
            running={
              run.isPending && run.variables && 'report_id' in run.variables ? run.variables.report_id : null
            }
            onRun={(r) =>
              run.mutate(
                { report_id: r.id },
                {
                  onSuccess: (res) => {
                    setResult({
                      run: { ...res, name: res.name === 'Report' ? r.name : res.name },
                      formats: r.formats,
                    });
                    toast.success('Report run', r.name);
                  },
                  onError: (e) => toast.error('Could not run the report', errorMessage(e)),
                },
              )
            }
          />
          <div className="grid gap-6 xl:grid-cols-2">
            <Schedules />
            <RecentExports />
          </div>
        </div>
      </Card>
      <ScheduleDialog
        open={scheduling}
        onClose={() => setScheduling(false)}
        choices={(lib.data ?? []).map((r) => ({ id: r.id, name: r.name }))}
      />
    </div>
  );
}
