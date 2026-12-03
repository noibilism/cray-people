'use client';

import Link from 'next/link';
import { useMemo, useState } from 'react';
import {
  Button,
  Card,
  FilterBar,
  Kpi,
  KpiGrid,
  PageHeader,
  Pagination,
  Panel,
  Select,
  useToast,
} from '@/components/ui';
import { StackedBars } from '@/components/charts';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatMoneyCompact } from '@/lib/format';
import { downloadCsv, downloadFrom, slug } from '@/features/ops/http';
import { moneyText, sumByCurrency, toAmount, totalsText } from '@/features/ops/money';
import { useEntities } from '@/features/ops/lookups';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { SearchBox } from '@/components/admin/ops/SearchBox';
import {
  FILE_KINDS,
  entityName,
  runStatusLabels,
  usePayrollRuns,
  type PayrollRun,
} from '@/features/reports/history';
import { ReportsNav } from './ReportsNav';

const PAGE = 12;

export function periodLabel(p: string | null | undefined): string {
  if (!p) return '-';
  const m = /^(\d{4})-(\d{2})/.exec(p);
  if (!m) return p;
  return new Intl.DateTimeFormat('en-GB', { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, 1)),
  );
}
const cur = (r: PayrollRun) => r.currency ?? undefined;
const gross = (r: PayrollRun) => toAmount(r.gross ?? r.gross_pay, cur(r));
const net = (r: PayrollRun) => toAmount(r.net ?? r.net_pay, cur(r));
const ded = (r: PayrollRun) => toAmount(r.deductions ?? r.total_deductions, cur(r));
const empl = (r: PayrollRun) => toAmount(r.employer_cost, cur(r));
const entityOf = (r: PayrollRun) => r.entity_name ?? entityName(r.entity);

export function PayrollHistoryView() {
  const ents = useEntities();
  const toast = useToast();
  const thisYear = new Date().getFullYear();
  const [entity, setEntity] = useState('');
  const [year, setYear] = useState(String(thisYear));
  const [status, setStatus] = useState('');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [fileRun, setFileRun] = useState('');
  const [busy, setBusy] = useState<string | null>(null);
  const q = usePayrollRuns({ entity, year, status });

  async function file(run: PayrollRun, kind: string, key: string = kind) {
    setBusy(key);
    try {
      await downloadFrom(
        `/admin/payroll/runs/${run.id}/files/${kind}`,
        `${slug(`${periodLabel(run.period)}-${entityOf(run)}-${kind}`)}.${kind === 'payslips' ? 'zip' : 'csv'}`,
      );
      toast.success('Download started');
    } catch (e) {
      toast.error('Could not download the file', errorMessage(e));
    } finally {
      setBusy(null);
    }
  }

  const all = useMemo(() => q.data?.data ?? [], [q.data]);
  const rows = useMemo(
    () =>
      all.filter(
        (r) =>
          !search || `${periodLabel(r.period)} ${entityOf(r)}`.toLowerCase().includes(search.toLowerCase()),
      ),
    [all, search],
  );
  const kpis = useMemo(() => {
    const g = totalsText(sumByCurrency(rows.filter((r) => r.status !== 'draft').map(gross)));
    const n = totalsText(sumByCurrency(rows.filter((r) => r.status !== 'draft').map(net)));
    const e = totalsText(sumByCurrency(rows.filter((r) => r.status !== 'draft').map(empl)));
    return { g, n, e, reversals: rows.filter((r) => r.status.startsWith('reversed')).length };
  }, [rows]);

  // Net pay by month, in the dominant currency only (never mix currencies in one chart).
  const chart = useMemo(() => {
    const byCur = sumByCurrency(rows.map(net));
    const top = Object.keys(byCur).sort((a, b) => (byCur[b] ?? 0) - (byCur[a] ?? 0))[0];
    const months = new Map<string, number>();
    for (const r of rows) {
      const a = net(r);
      if (!a || (a.currency ?? '') !== (top ?? '') || !r.period) continue;
      months.set(r.period.slice(0, 7), (months.get(r.period.slice(0, 7)) ?? 0) + a.minor);
    }
    const keys = Array.from(months.keys()).sort();
    return {
      currency: top,
      keys,
      values: keys.map((k) => months.get(k) ?? 0),
      multi: Object.keys(byCur).length > 1,
    };
  }, [rows]);

  const fileTarget = rows.find((r) => r.id === fileRun) ?? rows.find((r) => r.status === 'paid') ?? rows[0];

  const columns: GridColumn<PayrollRun>[] = [
    {
      key: 'period',
      header: 'Period',
      cell: (r) => <span className="font-bold">{periodLabel(r.period)}</span>,
    },
    { key: 'entity', header: 'Entity', cell: (r) => entityOf(r) || '-' },
    {
      key: 'people',
      header: 'People',
      align: 'right',
      cell: (r) => r.people ?? r.headcount ?? r.employee_count ?? '-',
    },
    {
      key: 'gross',
      header: 'Gross',
      align: 'right',
      cell: (r) => moneyText(r.gross ?? r.gross_pay, r.currency),
    },
    {
      key: 'deductions',
      header: 'Deductions',
      align: 'right',
      cell: (r) => moneyText(r.deductions ?? r.total_deductions, r.currency),
    },
    {
      key: 'net',
      header: 'Net pay',
      align: 'right',
      cell: (r) => <span className="font-bold">{moneyText(r.net ?? r.net_pay, r.currency)}</span>,
    },
    {
      key: 'employer',
      header: 'Employer cost',
      align: 'right',
      cell: (r) => moneyText(r.employer_cost, r.currency),
    },
    {
      key: 'status',
      header: 'Status',
      cell: (r) => <StatusChip thing="run" status={r.status} map={runStatusLabels} />,
    },
    { key: 'approved', header: 'Approved by', cell: (r) => r.approved_by ?? '-' },
    { key: 'paid', header: 'Paid', cell: (r) => formatDate(r.paid_at ?? r.pay_date) },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (r) => (
        <div className="flex justify-end gap-2">
          <Link
            href={`/admin/payroll/runs/${r.id}`}
            aria-label={`Open ${periodLabel(r.period)} run for ${entityOf(r)}`}
            className="text-[13px] font-bold text-royal underline"
          >
            Open
          </Link>
          <Button
            size="sm"
            variant="ghost"
            data-testid="btn-payslips"
            aria-label={`Payslips for ${periodLabel(r.period)} ${entityOf(r)}`}
            loading={busy === `payslips-${r.id}`}
            onClick={() => void file(r, 'payslips', `payslips-${r.id}`)}
          >
            Payslips
          </Button>
        </div>
      ),
    },
  ];

  return (
    <div data-testid="page-admin-reports-payroll-runs" className="space-y-6">
      <PageHeader
        title="Payroll run history"
        description="Every run, every entity. Open a run and re-download its files."
        actions={
          <Button
            variant="outline"
            icon="dl"
            data-testid="btn-export"
            disabled={rows.length === 0}
            onClick={() =>
              downloadCsv(
                `payroll-runs-${year || 'all'}.csv`,
                [
                  'Period',
                  'Entity',
                  'People',
                  'Currency',
                  'Gross',
                  'Deductions',
                  'Net',
                  'Employer cost',
                  'Status',
                  'Approved by',
                  'Paid',
                ],
                rows.map((r) => [
                  periodLabel(r.period),
                  entityOf(r),
                  r.people ?? r.headcount ?? r.employee_count,
                  gross(r)?.currency ?? r.currency,
                  (gross(r)?.minor ?? 0) / 100,
                  (ded(r)?.minor ?? 0) / 100,
                  (net(r)?.minor ?? 0) / 100,
                  (empl(r)?.minor ?? 0) / 100,
                  r.status,
                  r.approved_by,
                  r.paid_at ?? r.pay_date,
                ]),
              )
            }
          >
            Export
          </Button>
        }
      />
      <ReportsNav />
      <FilterBar>
        <SearchBox
          name="payroll-history"
          value={search}
          onChange={(v) => {
            setSearch(v);
            setPage(1);
          }}
          placeholder="Search by period or entity"
        />
        <Select
          data-testid="filter-entity"
          aria-label="Entity"
          className="w-52"
          value={entity}
          onChange={(e) => {
            setEntity(e.target.value);
            setPage(1);
          }}
        >
          <option value="">All entities</option>
          {(ents.data ?? []).map((e) => (
            <option key={e.id} value={e.id}>
              {e.name}
            </option>
          ))}
        </Select>
        <Select
          data-testid="filter-year"
          aria-label="Year"
          className="w-28"
          value={year}
          onChange={(e) => {
            setYear(e.target.value);
            setPage(1);
          }}
        >
          {[thisYear, thisYear - 1, thisYear - 2, thisYear - 3].map((y) => (
            <option key={y} value={y}>
              {y}
            </option>
          ))}
        </Select>
        <Select
          data-testid="filter-status"
          aria-label="Status"
          className="w-44"
          value={status}
          onChange={(e) => {
            setStatus(e.target.value);
            setPage(1);
          }}
        >
          <option value="">Any status</option>
          <option value="draft">Draft</option>
          <option value="approved">Approved</option>
          <option value="paid">Paid</option>
          <option value="reversed">Reversed</option>
        </Select>
      </FilterBar>
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.data.length === 0}
        empty={{
          title: 'No payroll runs for these filters',
          description: 'Try another year or entity.',
          icon: 'money',
        }}
      >
        {(d) => (
          <div className="space-y-6">
            <KpiGrid>
              <Kpi
                label={`Runs, ${year || 'all years'}`}
                value={d.page.total ?? rows.length}
                sub={`${rows.length} shown`}
              />
              <Kpi
                label="Gross paid"
                value={kpis.g.main}
                sub={kpis.g.more ? `+${kpis.g.more} more currencies` : `Net ${kpis.n.main}`}
              />
              <Kpi label="Employer cost" value={kpis.e.main} sub="incl. statutory contributions" />
              <Kpi
                label="Reversals"
                value={kpis.reversals}
                sub={kpis.reversals ? 'review in the run' : 'none this period'}
              />
            </KpiGrid>
            <Card padded={false} className="space-y-0">
              <div className="p-6 pb-3">
                <h2 className="text-[17px] font-extrabold tracking-tight">Run history</h2>
                <p className="text-[13px] text-muted">Newest first</p>
              </div>
              <div className="px-6 pb-6">
                <DataGrid
                  name="payroll-history"
                  caption="Payroll run history"
                  columns={columns}
                  rows={rows.slice((page - 1) * PAGE, page * PAGE)}
                  rowKey={(r) => r.id}
                  minWidth={1100}
                />
                <Pagination
                  className="mt-4"
                  page={page}
                  pageSize={PAGE}
                  total={rows.length}
                  onChange={setPage}
                />
                {(d.page.total ?? 0) > all.length ? (
                  <p className="mt-2 text-xs text-muted">
                    Showing the latest {all.length} of {d.page.total} runs. Narrow the filters to see others.
                  </p>
                ) : null}
              </div>
            </Card>
            <div className="grid gap-6 xl:grid-cols-2">
              <Panel
                title="Net pay by month"
                description={
                  chart.currency
                    ? `${chart.currency}${chart.multi ? ' only; other currencies are not shown' : ''}`
                    : undefined
                }
              >
                {chart.keys.length === 0 || !chart.currency ? (
                  <p className="py-6 text-center text-sm text-muted">No pay data to chart.</p>
                ) : (
                  <StackedBars
                    label={`Net pay by month in ${chart.currency}`}
                    data={chart.values.map((v) => [v / 100])}
                    labels={chart.keys.map((k) => periodLabel(k).split(' ')[0] ?? k)}
                    colors={['#1E498F']}
                    format={(v) => formatMoneyCompact(v * 100, chart.currency as string)}
                  />
                )}
              </Panel>
              <Panel
                title={fileTarget ? `Files for ${periodLabel(fileTarget.period)}` : 'Files'}
                description={fileTarget ? entityOf(fileTarget) : undefined}
                actions={
                  <Select
                    aria-label="Run for files"
                    data-testid="field-file-run"
                    className="w-56"
                    value={fileTarget?.id ?? ''}
                    onChange={(e) => setFileRun(e.target.value)}
                  >
                    {rows.map((r) => (
                      <option key={r.id} value={r.id}>
                        {periodLabel(r.period)}, {entityOf(r)}
                      </option>
                    ))}
                  </Select>
                }
              >
                <ul className="divide-y divide-line">
                  {FILE_KINDS.map((k) => (
                    <li key={k.kind} className="flex items-center justify-between gap-3 py-2.5">
                      <div>
                        <p className="text-sm font-bold">{k.label}</p>
                        <p className="text-xs text-muted">{k.hint}</p>
                      </div>
                      <Button
                        size="sm"
                        variant="outline"
                        icon="dl"
                        data-testid={`btn-file-${k.kind}`}
                        aria-label={`Download ${k.label}`}
                        disabled={!fileTarget}
                        loading={busy === k.kind}
                        onClick={() => fileTarget && void file(fileTarget, k.kind)}
                      >
                        Download
                      </Button>
                    </li>
                  ))}
                </ul>
                <p className="mt-3 text-xs text-muted">Downloads are written to the audit log.</p>
              </Panel>
            </div>
          </div>
        )}
      </QueryBoundary>
    </div>
  );
}
