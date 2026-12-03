'use client';

import { Donut } from '@/components/charts';
import { Panel } from '@/components/ui/Card';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatMoney, formatMoneyCompact } from '@/lib/format';
import { useExpenseStats } from '@/features/admin-expenses/hooks';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { QueryState } from '@/components/admin/workflow/QueryState';

const COLORS = ['#0B2E66', '#1E498F', '#6F9AD6', '#F6CD58', '#F76C6C', '#B4CDED'];

export function StatsPanel() {
  const q = useExpenseStats();
  const cur = useDefaultCurrency(q.data?.currency);
  const cats = q.data?.by_category ?? [];
  const months = q.data?.by_month ?? [];
  const total = cats.reduce((a, c) => a + c.total_minor, 0);
  return (
    <Panel title="Spend by category" description="Approved and paid claims.">
      <QueryState
        query={q}
        isEmpty={cats.length === 0 && months.length === 0}
        empty={{ title: 'No spend yet' }}
      >
        <div className="grid gap-6 md:grid-cols-2">
          <div data-testid="chart-expenses-by-category" className="flex flex-wrap items-center gap-6">
            <Donut
              parts={cats.map((c) => c.total_minor)}
              colors={cats.map((_, i) => COLORS[i % COLORS.length] as string)}
              center={formatMoneyCompact(total, cur)}
              sub="total"
              size={180}
              label="Expense spend by category"
              names={cats.map((c) => c.name ?? c.category)}
            />
            <ul className="space-y-2 text-sm">
              {cats.map((c, i) => (
                <li key={c.category} className="flex items-center gap-2">
                  <span
                    className="h-3 w-3 rounded-sm"
                    style={{ background: COLORS[i % COLORS.length] }}
                    aria-hidden="true"
                  />
                  <span className="font-semibold">{c.name ?? c.category}</span>
                  <span className="text-muted">{formatMoney(c.total_minor, cur)}</span>
                </li>
              ))}
            </ul>
          </div>
          <Table caption="Spend by month" minWidth={260}>
            <THead>
              <tr>
                <Th>Month</Th>
                <Th align="right">Spend</Th>
              </tr>
            </THead>
            <TBody>
              {months.map((m) => (
                <Tr key={m.month}>
                  <Td>{m.month}</Td>
                  <Td align="right">{formatMoney(m.total_minor, cur)}</Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      </QueryState>
    </Panel>
  );
}
