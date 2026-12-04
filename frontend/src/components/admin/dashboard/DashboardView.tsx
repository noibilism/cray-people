'use client';

import Link from 'next/link';
import { useEffect, useState, type ReactNode } from 'react';
import { AreaChart, Donut, Funnel, HBars, Heatmap, MovementBars, StackedBars, C } from '@/components/charts';
import {
  Avatar,
  ButtonLink,
  Chip,
  ErrorState,
  EmptyState,
  Kpi,
  KpiStrip,
  KpiCell,
  PageHeader,
  Panel,
  Skeleton,
  Stepper,
  Table,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  type ChipKind,
} from '@/components/ui';
import { useDashboard } from '@/features/dashboard/hooks';
import type { Dashboard } from '@/features/dashboard/schemas';
import { formatDateTime, formatMoneyCompact, formatNumber } from '@/lib/format';
import { errorMessage, isApiError } from '@/lib/errors';
import { Can } from '@/lib/auth/context';
import { FilterPicker, TabList } from '../people/form';

const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'workforce', label: 'Workforce' },
  { id: 'payroll', label: 'Payroll' },
  { id: 'talent', label: 'Talent' },
  { id: 'compliance', label: 'Compliance' },
];
const SERIES = [C.navy, C.royal, C.mid, C.sky, C.yellow, C.coral];

const yearStart = () => `${new Date().getFullYear()}-01-01`;
const today = () => new Date().toISOString().slice(0, 10);

function provKind(status: string): ChipKind {
  const s = status.toLowerCase();
  if (/healthy|ok|connected/.test(s)) return 'good';
  if (/fail|error|down/.test(s)) return 'bad';
  return 'warn';
}

function Block({ show, children }: { show: boolean; children: ReactNode }) {
  return show ? <>{children}</> : null;
}

export function DashboardView() {
  const [entity, setEntity] = useState('');
  const [from, setFrom] = useState(yearStart());
  const [to, setTo] = useState(today());
  const [tab, setTab] = useState('overview');
  const [deptLevel, setDeptLevel] = useState('1');
  const q = useDashboard({ entity, from, to, deptLevel: Number(deptLevel) });

  return (
    <div data-testid="page-admin" className="flex flex-col gap-6">
      <PageHeader
        title="Workforce overview"
        description={q.data?.entity_count ? `${q.data.entity_count} entities` : 'Group dashboard'}
        actions={
          <>
            <FilterPicker
              kind="entity"
              name="entity"
              label="Entity"
              value={entity}
              onChange={setEntity}
              allLabel="All entities"
            />
            <label className="flex items-center gap-2 text-[13px] font-semibold text-muted">
              From
              <input
                type="date"
                data-testid="filter-from"
                value={from}
                max={to}
                onChange={(e) => setFrom(e.target.value)}
                className="h-10 rounded-ctl border border-[#D5E2F5] bg-white px-2 text-sm font-semibold text-navy"
              />
            </label>
            <label className="flex items-center gap-2 text-[13px] font-semibold text-muted">
              To
              <input
                type="date"
                data-testid="filter-to"
                value={to}
                min={from}
                onChange={(e) => setTo(e.target.value)}
                className="h-10 rounded-ctl border border-[#D5E2F5] bg-white px-2 text-sm font-semibold text-navy"
              />
            </label>
            <label className="flex items-center gap-2 text-[13px] font-semibold text-muted">
              Departments
              <select
                data-testid="filter-dept-level"
                aria-label="Group department charts by level"
                value={deptLevel}
                onChange={(e) => setDeptLevel(e.target.value)}
                className="h-10 rounded-ctl border border-[#D5E2F5] bg-white px-2 text-sm font-semibold text-navy"
              >
                <option value="1">Top level</option>
                <option value="2">Down to level 2</option>
                <option value="3">Down to level 3</option>
                <option value="0">Full path</option>
              </select>
            </label>
            <Can permission="reports:read">
              <ButtonLink href="/admin/reports" variant="outline" icon="dl">
                Export
              </ButtonLink>
            </Can>
            <Can permission="payroll:read">
              <ButtonLink href="/admin/payroll" variant="accent" icon="play">
                Run payroll
              </ButtonLink>
            </Can>
          </>
        }
      />
      <TabList tabs={TABS} active={tab} onChange={setTab} label="Dashboard sections" />

      {q.isLoading ? (
        <DashboardSkeleton />
      ) : q.isError ? (
        <Panel title="Dashboard">
          <ErrorState
            message={errorMessage(q.error)}
            {...(isApiError(q.error) && q.error.requestId ? { requestId: q.error.requestId } : {})}
            onRetry={() => void q.refetch()}
          />
        </Panel>
      ) : q.data ? (
        <DashboardBody d={q.data} tab={tab} />
      ) : (
        <EmptyState
          icon="grid"
          title="No dashboard data yet"
          description="Data appears once people and payroll exist."
        />
      )}
    </div>
  );
}

function DashboardSkeleton() {
  return (
    <div className="flex flex-col gap-6" role="status" aria-label="Loading dashboard">
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-3 xl:grid-cols-6">
        {Array.from({ length: 6 }).map((_, i) => (
          <Skeleton key={i} className="h-32" />
        ))}
      </div>
      <Skeleton className="h-72" />
      <Skeleton className="h-72" />
    </div>
  );
}

/**
 * Staged rendering for the below-the-fold panels: 0 until first paint, 1 one frame later, 2 a task after that.
 * Lets the KPI row paint first and splits the chart work into separate, shorter main-thread tasks.
 */
function useAfterPaint(): 0 | 1 | 2 {
  const [stage, setStage] = useState<0 | 1 | 2>(0);
  useEffect(() => {
    let t1: ReturnType<typeof setTimeout> | undefined;
    let t2: ReturnType<typeof setTimeout> | undefined;
    const raf = requestAnimationFrame(() => {
      t1 = setTimeout(() => {
        setStage(1);
        t2 = setTimeout(() => setStage(2), 0);
      }, 0);
    });
    return () => {
      cancelAnimationFrame(raf);
      if (t1) clearTimeout(t1);
      if (t2) clearTimeout(t2);
    };
  }, []);
  return stage;
}

function DashboardBody({ d, tab }: { d: Dashboard; tab: string }) {
  const stage = useAfterPaint();
  const cur = d.currency;
  const money = (minor: number) => formatMoneyCompact(minor, cur);
  const k = d.kpis;
  const all = tab === 'overview';
  const show = (...t: string[]) => all || t.includes(tab);
  return (
    <>
      <p className="-mt-2 text-[13px] text-muted">
        {d.updated_at ? `Updated ${formatDateTime(d.updated_at)} · ` : ''}Data from payroll, HRIS and
        connected apps · Amounts in{' '}
        <span data-testid="dashboard-currency" className="font-bold">
          {cur}
        </span>
      </p>

      <Block show={all}>
        <KpiStrip>
          {k.headcount ? (
            <KpiCell data-testid="kpi-headcount">
              <Kpi
                flat
                label="Headcount"
                value={formatNumber(k.headcount.value)}
                {...(k.headcount.delta != null ? { delta: k.headcount.delta } : {})}
                sub={k.headcount.sub}
                spark={k.headcount.spark ?? []}
              />
            </KpiCell>
          ) : null}
          {k.payroll_cost ? (
            <KpiCell data-testid="kpi-payroll-cost">
              <Kpi
                flat
                label="Payroll cost"
                value={money(k.payroll_cost.value)}
                {...(k.payroll_cost.delta != null ? { delta: k.payroll_cost.delta, deltaInvert: true } : {})}
                sub={k.payroll_cost.sub}
                spark={k.payroll_cost.spark ?? []}
                color={C.navy}
              />
            </KpiCell>
          ) : null}
          {k.attrition ? (
            <KpiCell data-testid="kpi-attrition">
              <Kpi
                flat
                label="Attrition"
                value={`${k.attrition.value}%`}
                {...(k.attrition.delta != null ? { delta: k.attrition.delta, deltaInvert: true } : {})}
                sub={k.attrition.sub}
                spark={k.attrition.spark ?? []}
                color={C.coral}
              />
            </KpiCell>
          ) : null}
          {k.open_vacancies ? (
            <KpiCell data-testid="kpi-open-vacancies">
              <Kpi
                flat
                label="Open roles"
                value={formatNumber(k.open_vacancies.value)}
                {...(k.open_vacancies.delta != null ? { delta: k.open_vacancies.delta } : {})}
                sub={k.open_vacancies.sub}
                spark={k.open_vacancies.spark ?? []}
                color={C.mid}
              />
            </KpiCell>
          ) : null}
          {k.time_to_hire ? (
            <KpiCell data-testid="kpi-time-to-hire">
              <Kpi
                flat
                label="Time to hire"
                value={`${k.time_to_hire.value} d`}
                {...(k.time_to_hire.delta != null ? { delta: k.time_to_hire.delta, deltaInvert: true } : {})}
                sub={k.time_to_hire.sub}
                spark={k.time_to_hire.spark ?? []}
              />
            </KpiCell>
          ) : null}
          {k.compliance ? (
            <KpiCell data-testid="kpi-compliance">
              <Kpi
                flat
                label="Compliance"
                value={`${k.compliance.value}%`}
                {...(k.compliance.delta != null ? { delta: k.compliance.delta } : {})}
                sub={k.compliance.sub}
                spark={k.compliance.spark ?? []}
                color={C.yellow}
              />
            </KpiCell>
          ) : null}
          <KpiCell data-testid="kpi-pending-approvals">
            <Kpi
                flat
              label="Pending approvals"
              value={formatNumber(d.approvals?.total ?? 0)}
              sub={d.approvals?.breached ? `${d.approvals.breached} past SLA` : 'None past SLA'}
              color={C.coral}
            />
          </KpiCell>
        </KpiStrip>
      </Block>

      {/* Charts and tables are below the first screen: render them after first paint (fixed-height placeholder, no shift). */}
      {stage < 1 ? (
        <div aria-hidden="true" data-testid="dashboard-pending" className="min-h-[900px]" />
      ) : (
        <div className="grid gap-6 lg:grid-cols-3">
          <Block show={show('workforce')}>
            <Panel
              title="Headcount trend"
              className="lg:col-span-2"
              description="Headcount, hires and exits by month"
            >
              <div data-testid="chart-headcount">
                {d.headcount && d.headcount.values.length > 1 ? (
                  <AreaChart
                    values={d.headcount.values}
                    labels={d.headcount.labels}
                    label="Headcount by month"
                  />
                ) : (
                  <EmptyState
                    icon="chart"
                    title="No trend yet"
                    description="Needs at least two months of data."
                  />
                )}
              </div>
              <div data-testid="chart-movement" className="mt-2">
                {d.headcount && d.headcount.hires.length > 0 ? (
                  <MovementBars
                    hires={d.headcount.hires}
                    exits={d.headcount.exits}
                    labels={d.headcount.labels}
                  />
                ) : null}
              </div>
            </Panel>
            <Panel title="Headcount by entity" description={`${d.headcount_by_entity.length} entities`}>
              <div data-testid="chart-entity" className="flex flex-col items-center gap-4">
                {d.headcount_by_entity.length > 0 ? (
                  <>
                    <Donut
                      parts={d.headcount_by_entity.map((e) => e.value)}
                      colors={SERIES}
                      center={formatNumber(d.headcount_by_entity.reduce((a, e) => a + e.value, 0))}
                      sub="people"
                      names={d.headcount_by_entity.map((e) => e.name)}
                      label="Headcount by entity"
                    />
                    <ul className="w-full space-y-1.5 text-[13px]">
                      {d.headcount_by_entity.map((e, i) => (
                        <li key={e.name} className="flex items-center gap-2">
                          <span
                            aria-hidden="true"
                            className="h-2.5 w-2.5 rounded-full"
                            style={{ background: SERIES[i % SERIES.length] }}
                          />
                          <span className="flex-1 font-semibold">{e.name}</span>
                          <span className="font-extrabold tabular-nums">{e.value}</span>
                        </li>
                      ))}
                    </ul>
                  </>
                ) : (
                  <EmptyState icon="people" title="No entities" />
                )}
              </div>
            </Panel>
          </Block>

          <Block show={show('payroll')}>
            <Panel
              title={`Payroll cost by entity (${cur})`}
              className="lg:col-span-2"
              description="Monthly employer cost"
            >
              <div data-testid="chart-payroll">
                {d.payroll_by_entity && d.payroll_by_entity.labels.length > 0 ? (
                  <>
                    <StackedBars
                      data={d.payroll_by_entity.labels.map((_, i) =>
                        d.payroll_by_entity!.series.map((s) => s.values[i] ?? 0),
                      )}
                      labels={d.payroll_by_entity.labels}
                      colors={SERIES}
                      format={(v) => formatMoneyCompact(v, cur)}
                      label={`Payroll cost by entity in ${cur}`}
                    />
                    <ul className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs font-semibold text-muted">
                      {d.payroll_by_entity.series.map((s, i) => (
                        <li key={s.name} className="flex items-center gap-1.5">
                          <span
                            aria-hidden="true"
                            className="h-2.5 w-2.5 rounded-sm"
                            style={{ background: SERIES[i % SERIES.length] }}
                          />
                          {s.name}
                        </li>
                      ))}
                    </ul>
                  </>
                ) : (
                  <EmptyState icon="money" title="No payroll runs in this period" />
                )}
              </div>
            </Panel>
            {d.payroll_run ? (
              <Panel title={d.payroll_run.title} description={d.payroll_run.subtitle ?? undefined}>
                <div data-testid="payroll-run-stepper" className="flex flex-col gap-4">
                  <Stepper
                    steps={d.payroll_run.steps.map((s) => (s.date ? `${s.label} ${s.date}` : s.label))}
                    current={d.payroll_run.current}
                  />
                  <Can permission="payroll:read">
                    <ButtonLink
                      href={d.payroll_run.href ?? '/admin/payroll'}
                      variant="outline"
                      size="sm"
                      className="self-start"
                    >
                      Open payroll run
                    </ButtonLink>
                  </Can>
                </div>
              </Panel>
            ) : (
              <Panel title="Payroll run">
                <EmptyState icon="money" title="No run in progress" />
              </Panel>
            )}
          </Block>

          <Block show={show('workforce')}>
            <Panel title="Attrition by department" description="12 months, annualised">
              <div data-testid="chart-attrition-by-department">
                {d.attrition_by_department && d.attrition_by_department.rows.length > 0 ? (
                  <HBars
                    rows={d.attrition_by_department.rows.map((r) => ({ ...r, color: C.royal }))}
                    {...(d.attrition_by_department.target != null
                      ? { target: d.attrition_by_department.target }
                      : {})}
                    max={Math.max(30, ...d.attrition_by_department.rows.map((r) => r.value + 4))}
                    label="Attrition by department against target"
                  />
                ) : (
                  <EmptyState icon="chart" title="No exits in this period" />
                )}
              </div>
            </Panel>
          </Block>

          <Block show={stage >= 2 && show('talent')}>
            <Panel title="Hiring funnel" description="Last 90 days">
              <div data-testid="chart-funnel">
                {d.funnel.length > 0 ? (
                  <Funnel
                    stages={d.funnel.map((s, i) => ({ ...s, color: SERIES[i % SERIES.length] ?? C.sky }))}
                    label="Hiring funnel"
                  />
                ) : (
                  <EmptyState icon="case" title="No applications yet" />
                )}
              </div>
            </Panel>
          </Block>

          <Block show={stage >= 2 && show('talent', 'workforce')}>
            <Panel
              title="Approvals queue"
              description={
                d.approvals
                  ? `${d.approvals.total} pending${d.approvals.breached ? ` · ${d.approvals.breached} breached` : ''}`
                  : undefined
              }
              className={all ? 'lg:col-span-2' : 'lg:col-span-3'}
              padded={false}
            >
              <div data-testid="approvals-queue">
                {d.approvals && d.approvals.items.length > 0 ? (
                  <Table caption="Approvals queue" minWidth={560} className="rounded-none border-0">
                    <THead>
                      <Tr>
                        <Th>Request</Th>
                        <Th>Employee</Th>
                        <Th>Entity</Th>
                        <Th>Waiting</Th>
                        <Th>
                          <span className="sr-only">Action</span>
                        </Th>
                      </Tr>
                    </THead>
                    <TBody>
                      {d.approvals.items.map((a) => (
                        <Tr key={a.id} data-testid="row-approval">
                          <Td className="font-bold">{a.type}</Td>
                          <Td>
                            <span className="flex items-center gap-2">
                              <Avatar name={a.employee} size={28} />
                              <span>
                                {a.employee}
                                {a.department_path || a.department ? (
                                  <span className="block text-xs text-muted">{a.department_path || a.department}</span>
                                ) : null}
                              </span>
                            </span>
                          </Td>
                          <Td>{a.entity ?? '-'}</Td>
                          <Td>
                            {a.breached ? (
                              <Chip kind="bad">{a.waiting ?? 'SLA breached'}</Chip>
                            ) : (
                              (a.waiting ?? '-')
                            )}
                          </Td>
                          <Td align="right">
                            <Link
                              href={a.href ?? '/admin/people'}
                              data-testid="btn-review"
                              aria-label={`Review ${a.type} for ${a.employee}`}
                              className="text-[13px] font-bold text-royal hover:underline"
                            >
                              Review
                            </Link>
                          </Td>
                        </Tr>
                      ))}
                    </TBody>
                  </Table>
                ) : (
                  <EmptyState
                    icon="check"
                    title="Nothing waiting for you"
                    description="New requests appear here."
                  />
                )}
              </div>
            </Panel>
          </Block>

          <Block show={stage >= 2 && show('compliance')}>
            <Panel
              title="Training compliance"
              description="By department and course"
              className="lg:col-span-2"
            >
              <div data-testid="chart-compliance-heatmap">
                {d.compliance && d.compliance.rows.length > 0 ? (
                  <Heatmap
                    rows={d.compliance.rows}
                    cols={d.compliance.cols}
                    values={d.compliance.values}
                    label="Training compliance by department and course"
                  />
                ) : (
                  <EmptyState icon="book" title="No mandatory courses assigned" />
                )}
              </div>
            </Panel>
            <Panel title="Needs attention" description="Next 30 days">
              {d.attention.length > 0 ? (
                <ul className="divide-y divide-soft" data-testid="needs-attention">
                  {d.attention.map((a) => (
                    <li key={a.key} className="flex items-center gap-3 py-2.5">
                      <div className="min-w-0 flex-1">
                        <Link href={a.href ?? '/admin/people'} className="text-sm font-bold hover:underline">
                          {a.label}
                        </Link>
                        {a.detail ? <p className="text-xs text-muted">{a.detail}</p> : null}
                      </div>
                      <Chip kind={a.count > 0 ? 'warn' : 'good'}>{a.count}</Chip>
                    </li>
                  ))}
                </ul>
              ) : (
                <EmptyState icon="check" title="All clear" />
              )}
            </Panel>
            <Panel title="Provisioning health" description="Integrations">
              {d.provisioning.length > 0 ? (
                <ul className="divide-y divide-soft" data-testid="provisioning-health">
                  {d.provisioning.map((p) => (
                    <li key={p.provider} className="flex items-center gap-3 py-2.5">
                      <span className="flex-1 text-sm font-bold">{p.name}</span>
                      <Chip kind={provKind(p.status)}>{p.detail ?? p.status}</Chip>
                    </li>
                  ))}
                </ul>
              ) : (
                <EmptyState icon="link" title="No integrations connected" />
              )}
            </Panel>
          </Block>

          <Block show={stage >= 2 && all}>
            <Panel title="Upcoming" description="Onboarding, offboarding and payroll">
              {d.upcoming.length > 0 ? (
                <ul className="divide-y divide-soft" data-testid="upcoming">
                  {d.upcoming.map((u, i) => (
                    <li key={`${u.date}-${i}`} className="flex items-center gap-3 py-2.5">
                      <div className="min-w-0 flex-1">
                        <p className="text-xs font-bold text-muted">{u.date}</p>
                        <p className="text-sm font-bold">{u.title}</p>
                        {u.detail ? <p className="text-xs text-muted">{u.detail}</p> : null}
                      </div>
                      {u.count != null ? <Chip kind="info">{u.count}</Chip> : null}
                    </li>
                  ))}
                </ul>
              ) : (
                <EmptyState icon="cal" title="Nothing scheduled" />
              )}
            </Panel>
          </Block>
        </div>
      )}
    </>
  );
}
