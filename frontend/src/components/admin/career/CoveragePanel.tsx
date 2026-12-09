'use client';

import { useState } from 'react';
import { Button, Input, Kpi, KpiCell, KpiStrip, Panel, useToast } from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatDateTime } from '@/lib/format';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { EntitySelect } from '@/components/selects';
import { useCareerSettings, useCoverage, useSaveCareerSettings } from '@/features/career/hooks';
import type { CoverageRow } from '@/features/career/schemas';

const sum = (rows: CoverageRow[], k: keyof Omit<CoverageRow, 'entity' | 'entityId'>) => rows.reduce((n, r) => n + r[k], 0);

/** The date plans are due by. Anyone who can see Career and growth reads it; people with career manage access change it. */
function DueDateControl() {
  const q = useCareerSettings();
  const save = useSaveCareerSettings();
  const toast = useToast();
  const saved = q.data?.planDueDate ?? '';
  const [draft, setDraft] = useState<string | null>(null);
  const value = draft ?? saved;
  const [error, setError] = useState('');
  const dirty = draft !== null && draft !== saved;

  function submit(next: string) {
    if (next && !/^\d{4}-\d{2}-\d{2}$/.test(next)) return setError('Enter a valid date');
    setError('');
    save.mutate(
      { plan_due_date: next || null },
      {
        onSuccess: () => {
          toast.success(next ? 'Plan due date saved' : 'Plan due date cleared');
          setDraft(null);
        },
        onError: (e) => setError(errorMessage(e)),
      },
    );
  }
  return (
    <Panel
      title="Plans due by"
      description="Everyone on a ladder should have a development plan with a goal by this date. Leave it empty for no deadline."
    >
      <div data-testid="plan-due-control" className="space-y-2">
        {q.isLoading ? <p className="text-[13px] text-muted">Loading the due date...</p> : null}
        {q.isError ? (
          <p role="alert" data-testid="error-plan-due-load" className="text-[13px] font-semibold text-bad">
            {errorMessage(q.error)}
          </p>
        ) : null}
        <div className="flex flex-wrap items-end gap-3">
          <div>
            <label htmlFor="plan-due-date" className="mb-1 block text-[13px] font-bold">
              Due date
            </label>
            <Input
              id="plan-due-date"
              type="date"
              data-testid="field-plan-due-date"
              value={value}
              disabled={q.isLoading || q.isError}
              onChange={(e) => setDraft(e.target.value)}
              aria-invalid={error ? true : undefined}
            />
          </div>
          <Can permission="career:manage">
            <Button data-testid="btn-save-plan-due" disabled={!dirty} loading={save.isPending} onClick={() => submit(value)}>
              Save date
            </Button>
            {saved && draft === null ? (
              <Button variant="outline" data-testid="btn-clear-plan-due" loading={save.isPending} onClick={() => submit('')}>
                Clear date
              </Button>
            ) : null}
          </Can>
        </div>
        {error ? (
          <p role="alert" data-testid="error-plan-due" className="text-xs font-semibold text-bad">
            {error}
          </p>
        ) : null}
        <p data-testid="plan-due-who" className="text-[13px] text-muted">
          {saved ? `Currently ${formatDate(saved)}. ` : 'No date set. '}
          {q.data?.updatedBy ? `Last changed by ${q.data.updatedBy}${q.data.updatedAt ? ` on ${formatDateTime(q.data.updatedAt)}` : ''}. ` : ''}
          Only people with career manage access can change it.
        </p>
      </div>
    </Panel>
  );
}

export function CoveragePanel() {
  const [entity, setEntity] = useState('');
  const q = useCoverage(entity);
  const columns: GridColumn<CoverageRow>[] = [
    { key: 'entity', header: 'Entity', cell: (r) => <span className="font-bold">{r.entity}</span> },
    { key: 'employees', header: 'People', align: 'right', cell: (r) => r.employees },
    { key: 'mapped', header: 'On a ladder', align: 'right', cell: (r) => r.mapped },
    { key: 'plan', header: 'With an active plan', align: 'right', cell: (r) => r.withActivePlan },
    { key: 'overdue', header: 'Overdue plans', align: 'right', cell: (r) => r.withPlanOverdue },
    { key: 'goals', header: 'Goals set', align: 'right', cell: (r) => r.goalsTotal },
    { key: 'course', header: 'Goals with a course', align: 'right', cell: (r) => r.goalsWithCourse },
    { key: 'done', header: 'Goals done', align: 'right', cell: (r) => r.goalsDone },
    { key: 'courses', header: 'Courses finished from plans', align: 'right', cell: (r) => r.coursesCompleted },
  ];
  return (
    <div data-testid="panel-coverage-body" className="space-y-4">
      <DueDateControl />
      <div className="w-64">
        <EntitySelect
          name="coverage-entity"
          aria-label="Filter by entity"
          data-testid="filter-coverage-entity"
          emptyLabel="All entities"
          value={entity}
          onChange={setEntity}
        />
      </div>
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'Nothing to count yet',
          description: 'Map people to a ladder on the People tab. Numbers appear as they set up plans.',
          icon: 'chart',
        }}
      >
        {(rows) => (
          <div className="space-y-4">
            <KpiStrip>
              <KpiCell data-testid="kpi-mapped">
                <Kpi flat label="On a ladder" value={sum(rows, 'mapped')} sub={`of ${sum(rows, 'employees')} people`} />
              </KpiCell>
              <KpiCell data-testid="kpi-plans">
                <Kpi flat label="With an active plan" value={sum(rows, 'withActivePlan')} />
              </KpiCell>
              <KpiCell data-testid="kpi-overdue">
                <Kpi flat label="Plans overdue" value={sum(rows, 'withPlanOverdue')} />
              </KpiCell>
              <KpiCell data-testid="kpi-goals">
                <Kpi flat label="Goals set" value={sum(rows, 'goalsTotal')} sub={`${sum(rows, 'goalsDone')} done`} />
              </KpiCell>
              <KpiCell data-testid="kpi-courses">
                <Kpi flat label="Goals with a course" value={sum(rows, 'goalsWithCourse')} />
              </KpiCell>
              <KpiCell data-testid="kpi-completed">
                <Kpi flat label="Courses finished from plans" value={sum(rows, 'coursesCompleted')} />
              </KpiCell>
            </KpiStrip>
            <Panel title="By entity" padded={false}>
              <DataGrid name="career-coverage" caption="Career coverage by entity" columns={columns} rows={rows} rowKey={(r) => r.entityId} minWidth={900} />
            </Panel>
          </div>
        )}
      </QueryBoundary>
    </div>
  );
}
