'use client';

import { useState } from 'react';
import {
  Button,
  ButtonLink,
  Card,
  FilterBar,
  Kpi,
  KpiGrid,
  PageHeader,
  Pagination,
  Panel,
  Select,
} from '@/components/ui';
import { AreaChart, HBars } from '@/components/charts';
import { useDebounced } from '@/components/ui/FilterBar';
import { Can } from '@/lib/auth/context';
import { formatDate, formatMoneyCompact } from '@/lib/format';
import { downloadCsv } from '@/features/ops/http';
import { moneyText, toAmount } from '@/features/ops/money';
import { useEntities } from '@/features/ops/lookups';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { SearchBox } from '@/components/admin/ops/SearchBox';
import {
  claimStatusMap,
  entityName,
  useClaims,
  useExpenseStats,
  type Claim,
} from '@/features/reports/history';
import { ReportsNav } from './ReportsNav';

const CATEGORIES = ['Travel', 'Meals', 'Software', 'Equipment', 'Training', 'Internet', 'Other'];
const refOf = (c: Claim) => c.number ?? c.reference ?? c.id;
const who = (c: Claim) => c.employee_name ?? c.employee ?? '-';

function Stats({ entity, months }: { entity: string; months: string }) {
  const q = useExpenseStats({ entity, months });
  return (
    <QueryBoundary query={q} rows={2}>
      {(s) => {
        const cur = s.currency ?? toAmount(s.paid_total)?.currency ?? undefined;
        const money = (v: number) => (cur ? formatMoneyCompact(v, cur) : String(Math.round(v / 100)));
        const cats = s.by_category;
        const max = Math.max(1, ...cats.map((c) => c.amount / 100 / 1e6));
        return (
          <div className="space-y-6">
            <KpiGrid>
              <Kpi
                label="Claims in period"
                value={(s.total_claims ?? 0).toLocaleString()}
                sub={s.claims_this_month != null ? `${s.claims_this_month} this month` : undefined}
              />
              <Kpi
                label="Paid"
                value={moneyText(s.paid_total, cur)}
                sub={s.avg_claim != null ? `Avg claim ${moneyText(s.avg_claim, cur)}` : undefined}
              />
              <Kpi
                label="Avg approval time"
                value={s.avg_approval_days != null ? `${s.avg_approval_days} days` : '-'}
                sub={s.sla_days != null ? `SLA ${s.sla_days} days` : undefined}
              />
              <Kpi
                label="Flagged"
                value={s.flagged ?? 0}
                sub={s.flagged_pct != null ? `${s.flagged_pct}% of claims` : undefined}
              />
            </KpiGrid>
            <div className="grid gap-6 xl:grid-cols-2">
              <Panel title="Spend by category" description={cur ? `${cur} millions` : undefined}>
                {cats.length === 0 ? (
                  <p className="py-6 text-center text-sm text-muted">No spend in this period.</p>
                ) : (
                  <HBars
                    label="Spend by category"
                    max={Math.ceil(max)}
                    unit="M"
                    rows={cats.map((c) => ({
                      name: c.category,
                      value: Math.round((c.amount / 100 / 1e6) * 10) / 10,
                    }))}
                  />
                )}
              </Panel>
              <Panel title="Monthly spend" description={cur ? `${cur} millions` : undefined}>
                {s.by_month.length < 2 ? (
                  <p className="py-6 text-center text-sm text-muted">Not enough months to chart.</p>
                ) : (
                  <AreaChart
                    label="Monthly spend"
                    values={s.by_month.map((m) => m.amount / 100)}
                    labels={s.by_month.map((m) => m.month)}
                    format={(v) => money(v * 100)}
                  />
                )}
              </Panel>
            </div>
          </div>
        );
      }}
    </QueryBoundary>
  );
}

export function ExpenseHistoryView() {
  const ents = useEntities();
  const [search, setSearch] = useState('');
  const [entity, setEntity] = useState('');
  const [category, setCategory] = useState('');
  const [status, setStatus] = useState('');
  const [months, setMonths] = useState('12');
  const [page, setPage] = useState(1);
  const dq = useDebounced(search, 300);
  const q = useClaims({ q: dq, entity, category, status, months }, page);
  const reset = () => setPage(1);

  const columns: GridColumn<Claim>[] = [
    {
      key: 'ref',
      header: 'Claim',
      cell: (c) => <span className="font-mono text-[13px] font-bold">{refOf(c)}</span>,
    },
    { key: 'date', header: 'Date', cell: (c) => formatDate(c.date ?? c.submitted_at) },
    { key: 'employee', header: 'Employee', cell: (c) => who(c) },
    { key: 'entity', header: 'Entity', cell: (c) => entityName(c.entity) || '-' },
    { key: 'category', header: 'Category', cell: (c) => c.category ?? '-' },
    {
      key: 'description',
      header: 'Description',
      cell: (c) => <span className="line-clamp-1 max-w-[260px]">{c.description ?? c.merchant ?? '-'}</span>,
    },
    {
      key: 'amount',
      header: 'Amount',
      align: 'right',
      cell: (c) => <span className="font-bold">{moneyText(c.amount, c.currency)}</span>,
    },
    {
      key: 'status',
      header: 'Status',
      cell: (c) => (
        <StatusChip
          thing="expense"
          status={c.flagged && c.status !== 'rejected' ? 'flagged' : c.status}
          map={claimStatusMap}
        />
      ),
    },
    { key: 'approver', header: 'Approver', cell: (c) => c.approver ?? '-' },
  ];

  return (
    <div data-testid="page-admin-reports-expenses" className="space-y-6">
      <PageHeader
        title="Expense history"
        description="Every claim ever filed, who approved it and when it was paid."
        actions={
          <>
            <Can permission="expenses:policy">
              <ButtonLink href="/admin/expenses" variant="outline">
                Expense approvals
              </ButtonLink>
            </Can>
            <Button
              variant="outline"
              icon="dl"
              data-testid="btn-export"
              disabled={!q.data || q.data.data.length === 0}
              onClick={() =>
                q.data &&
                downloadCsv(
                  'expense-ledger.csv',
                  [
                    'Claim',
                    'Date',
                    'Employee',
                    'Entity',
                    'Category',
                    'Description',
                    'Currency',
                    'Amount',
                    'Status',
                    'Approver',
                  ],
                  q.data.data.map((c) => [
                    refOf(c),
                    c.date ?? c.submitted_at,
                    who(c),
                    entityName(c.entity),
                    c.category,
                    c.description ?? c.merchant,
                    toAmount(c.amount, c.currency)?.currency,
                    (toAmount(c.amount, c.currency)?.minor ?? 0) / 100,
                    c.status,
                    c.approver,
                  ]),
                )
              }
            >
              Export this page
            </Button>
          </>
        }
      />
      <ReportsNav />
      <FilterBar>
        <SearchBox
          name="expense-history"
          value={search}
          onChange={(v) => {
            setSearch(v);
            reset();
          }}
          placeholder="Search claim, employee or merchant"
        />
        <Select
          data-testid="filter-entity"
          aria-label="Entity"
          className="w-52"
          value={entity}
          onChange={(e) => {
            setEntity(e.target.value);
            reset();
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
          data-testid="filter-period"
          aria-label="Period"
          className="w-44"
          value={months}
          onChange={(e) => {
            setMonths(e.target.value);
            reset();
          }}
        >
          <option value="3">Last 3 months</option>
          <option value="6">Last 6 months</option>
          <option value="12">Last 12 months</option>
          <option value="ytd">Year to date</option>
          <option value="">All time</option>
        </Select>
        <Select
          data-testid="filter-category"
          aria-label="Category"
          className="w-44"
          value={category}
          onChange={(e) => {
            setCategory(e.target.value);
            reset();
          }}
        >
          <option value="">All categories</option>
          {CATEGORIES.map((c) => (
            <option key={c} value={c}>
              {c}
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
            reset();
          }}
        >
          <option value="">Any status</option>
          <option value="submitted">Awaiting approval</option>
          <option value="approved">Approved</option>
          <option value="paid">Paid</option>
          <option value="rejected">Rejected</option>
          <option value="flagged">Flagged</option>
        </Select>
      </FilterBar>
      <Stats entity={entity} months={months} />
      <Card>
        <h2 className="mb-1 text-[17px] font-extrabold tracking-tight">Claim ledger</h2>
        <p className="mb-4 text-[13px] text-muted">Newest first</p>
        <QueryBoundary
          query={q}
          isEmpty={(d) => d.data.length === 0}
          empty={{
            title: 'No claims match',
            description: 'Try a wider period or clear a filter.',
            icon: 'card',
          }}
        >
          {(d) => (
            <div className="space-y-4">
              <DataGrid
                name="expense-history"
                caption="Expense claims"
                columns={columns}
                rows={d.data}
                rowKey={(r) => r.id}
                minWidth={1000}
              />
              <Pagination
                page={page}
                pageSize={25}
                total={d.page.total ?? d.data.length}
                onChange={setPage}
              />
            </div>
          )}
        </QueryBoundary>
      </Card>
    </div>
  );
}
