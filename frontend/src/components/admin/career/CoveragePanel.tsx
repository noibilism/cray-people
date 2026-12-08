'use client';

import { useState } from 'react';
import { Kpi, KpiCell, KpiStrip, Panel } from '@/components/ui';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { EntitySelect } from '@/components/selects';
import { useCoverage } from '@/features/career/hooks';
import type { CoverageRow } from '@/features/career/schemas';

const sum = (rows: CoverageRow[], k: keyof Omit<CoverageRow, 'entity' | 'entityId'>) => rows.reduce((n, r) => n + r[k], 0);

export function CoveragePanel() {
  const [entity, setEntity] = useState('');
  const q = useCoverage(entity);
  const columns: GridColumn<CoverageRow>[] = [
    { key: 'entity', header: 'Entity', cell: (r) => <span className="font-bold">{r.entity}</span> },
    { key: 'employees', header: 'People', align: 'right', cell: (r) => r.employees },
    { key: 'mapped', header: 'On a ladder', align: 'right', cell: (r) => r.mapped },
    { key: 'plan', header: 'With an active plan', align: 'right', cell: (r) => r.withActivePlan },
    { key: 'goals', header: 'Goals set', align: 'right', cell: (r) => r.goalsTotal },
    { key: 'course', header: 'Goals with a course', align: 'right', cell: (r) => r.goalsWithCourse },
    { key: 'done', header: 'Goals done', align: 'right', cell: (r) => r.goalsDone },
    { key: 'courses', header: 'Courses finished from plans', align: 'right', cell: (r) => r.coursesCompleted },
  ];
  return (
    <div data-testid="panel-coverage-body" className="space-y-4">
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
              <DataGrid name="career-coverage" caption="Career coverage by entity" columns={columns} rows={rows} rowKey={(r) => r.entityId} minWidth={820} />
            </Panel>
          </div>
        )}
      </QueryBoundary>
    </div>
  );
}
