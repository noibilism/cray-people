'use client';

import { useState } from 'react';
import { Button, Card, Drawer, Kpi, KpiGrid, PageHeader, Progress, useToast } from '@/components/ui';
import { Heatmap } from '@/components/charts';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { TabBar, TabPanel } from '@/components/admin/ops/TabBar';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import {
  courseStatusMap,
  useCompliance,
  useCourseStats,
  useCourses,
  usePublishCourse,
  type Course,
} from '@/features/courses';
import { AssignDialog, CourseDialog } from './CourseDialogs';

function StatsDrawer({ course, onClose }: { course: Course | null; onClose: () => void }) {
  const q = useCourseStats(course?.id ?? null);
  return (
    <Drawer open={course !== null} onClose={onClose} title={course ? `${course.title}: stats` : 'Stats'}>
      <div data-testid="panel-course-stats">
        <QueryBoundary query={q} rows={3}>
          {(s) => (
            <KpiGrid min={150}>
              <Kpi label="Assigned" value={s.assigned ?? 0} />
              <Kpi label="Completed" value={s.completed ?? 0} />
              <Kpi label="In progress" value={s.in_progress ?? 0} />
              <Kpi label="Overdue" value={s.overdue ?? 0} />
              <Kpi label="Average score" value={s.avg_score != null ? `${Math.round(s.avg_score)}%` : '-'} />
              <Kpi label="Pass rate" value={s.pass_rate != null ? `${Math.round(s.pass_rate)}%` : '-'} />
            </KpiGrid>
          )}
        </QueryBoundary>
      </div>
    </Drawer>
  );
}

function Library() {
  const q = useCourses();
  const publish = usePublishCourse();
  const toast = useToast();
  const [assigning, setAssigning] = useState<Course | null>(null);
  const [stats, setStats] = useState<Course | null>(null);

  const columns: GridColumn<Course>[] = [
    {
      key: 'title',
      header: 'Course',
      cell: (c) => (
        <div>
          <p className="font-bold">{c.title}</p>
          {c.category ? <p className="text-xs text-muted">{c.category}</p> : null}
        </div>
      ),
    },
    {
      key: 'status',
      header: 'Status',
      cell: (c) => <StatusChip thing="course" status={c.status} map={courseStatusMap} />,
    },
    { key: 'assigned', header: 'Assigned', align: 'right', cell: (c) => c.assigned ?? 0 },
    {
      key: 'completion',
      header: 'Complete',
      className: 'w-40',
      cell: (c) =>
        c.completion_pct != null ? (
          <div className="flex items-center gap-2">
            <Progress label={`${c.title} completion`} value={c.completion_pct} className="max-w-[90px]" />
            <span className="text-xs font-bold">{Math.round(c.completion_pct)}%</span>
          </div>
        ) : (
          <span className="text-muted">-</span>
        ),
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (c) => (
        <div className="flex justify-end gap-2">
          <Button
            size="sm"
            variant="ghost"
            data-testid="btn-stats"
            aria-label={`Stats for ${c.title}`}
            onClick={() => setStats(c)}
          >
            Stats
          </Button>
          <Can permission="learning:manage">
            {c.status === 'draft' ? (
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-publish"
                loading={publish.isPending && publish.variables === c.id}
                onClick={() =>
                  publish.mutate(c.id, {
                    onSuccess: () => toast.success('Course published', c.title),
                    onError: (e) => toast.error('Could not publish', errorMessage(e)),
                  })
                }
              >
                Publish
              </Button>
            ) : null}
            {c.status === 'published' ? (
              <Button size="sm" variant="outline" data-testid="btn-assign" onClick={() => setAssigning(c)}>
                Assign
              </Button>
            ) : null}
          </Can>
        </div>
      ),
    },
  ];

  return (
    <>
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'No courses yet',
          description: 'Upload a video, PDF or SCORM package to create the first one.',
          icon: 'lib',
        }}
      >
        {(rows) => (
          <DataGrid
            name="courses"
            caption="Course library"
            columns={columns}
            rows={rows}
            rowKey={(r) => r.id}
            minWidth={680}
          />
        )}
      </QueryBoundary>
      <AssignDialog course={assigning} onClose={() => setAssigning(null)} />
      <StatsDrawer course={stats} onClose={() => setStats(null)} />
    </>
  );
}

function ComplianceTab() {
  const q = useCompliance(true);
  return (
    <QueryBoundary query={q}>
      {(d) => {
        const hm =
          d.heatmap && d.heatmap.rows.length
            ? d.heatmap
            : {
                rows: ['All people'],
                cols: d.courses.map((c) => c.title),
                values: [d.courses.map((c) => Math.round(c.completion_pct ?? 0))],
              };
        return (
          <div className="space-y-6">
            <div data-testid="compliance-heatmap" className="overflow-x-auto">
              {hm.cols.length === 0 ? (
                <p className="py-8 text-center text-sm text-muted">
                  No mandatory courses are assigned yet. Assign a course to start tracking compliance.
                </p>
              ) : (
                <div style={{ minWidth: 120 + hm.cols.length * 72 }}>
                  <Heatmap
                    rows={hm.rows}
                    cols={hm.cols}
                    values={hm.values}
                    label="Completion by department and course"
                  />
                </div>
              )}
            </div>
            {d.courses.length > 0 ? (
              <DataGrid
                name="compliance"
                caption="Compliance by course"
                minWidth={520}
                rows={d.courses}
                rowKey={(c) => c.id ?? c.title}
                columns={[
                  {
                    key: 'course',
                    header: 'Course',
                    cell: (c) => <span className="font-bold">{c.title}</span>,
                  },
                  { key: 'assigned', header: 'Assigned', align: 'right', cell: (c) => c.assigned ?? 0 },
                  {
                    key: 'complete',
                    header: 'Complete',
                    align: 'right',
                    cell: (c) => `${Math.round(c.completion_pct ?? 0)}%`,
                  },
                  { key: 'overdue', header: 'Overdue', align: 'right', cell: (c) => c.overdue ?? 0 },
                ]}
              />
            ) : null}
          </div>
        );
      }}
    </QueryBoundary>
  );
}

export function CoursesView() {
  const [tab, setTab] = useState('library');
  const [creating, setCreating] = useState(false);
  return (
    <div data-testid="page-admin-courses" className="space-y-6">
      <PageHeader
        title="Course library"
        description="Upload and assign trainings, and track compliance."
        actions={
          <Can permission="learning:manage">
            <Button icon="plus" data-testid="btn-new-course" onClick={() => setCreating(true)}>
              New course
            </Button>
          </Can>
        }
      />
      <Card padded={false}>
        <div className="px-4 pt-2">
          <TabBar
            idPrefix="courses"
            label="Course sections"
            active={tab}
            onChange={setTab}
            tabs={[
              { key: 'library', label: 'Library' },
              { key: 'compliance', label: 'Compliance' },
            ]}
          />
        </div>
        <div className="p-6">
          <TabPanel idPrefix="courses" name="library" active={tab}>
            <Library />
          </TabPanel>
          <TabPanel idPrefix="courses" name="compliance" active={tab}>
            <ComplianceTab />
          </TabPanel>
        </div>
      </Card>
      <CourseDialog open={creating} onClose={() => setCreating(false)} />
    </div>
  );
}
