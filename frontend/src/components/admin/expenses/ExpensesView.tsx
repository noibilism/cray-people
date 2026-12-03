'use client';

import { useState } from 'react';
import { Button, ButtonLink } from '@/components/ui/Button';
import { PageHeader } from '@/components/ui/Card';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { formatMoney, formatNumber } from '@/lib/format';
import { useExpenseStats } from '@/features/admin-expenses/hooks';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { TabBar, TabPanel } from '@/components/admin/workflow/TabBar';
import { CategoriesPanel } from './CategoriesPanel';
import { PolicyPanel } from './PolicyPanel';
import { QueuePanel } from './QueuePanel';
import { StatsPanel } from './StatsPanel';

export function ExpensesView() {
  const [tab, setTab] = useState('queue');
  const stats = useExpenseStats();
  const cur = useDefaultCurrency(stats.data?.currency);
  const s = stats.data?.summary;
  const m = (v: number | null | undefined) => (v == null ? '-' : formatMoney(v, cur, { compact: true }));
  const n = (v: number | null | undefined) => (v == null ? '-' : formatNumber(v));
  return (
    <div data-testid="page-admin-expenses" className="space-y-5">
      <PageHeader
        title="Expenses"
        description="Approve and reimburse claims."
        actions={
          <>
            <ButtonLink href="/admin/reports/expenses" variant="outline" icon="clock">
              Expense history
            </ButtonLink>
            <Button variant="outline" icon="settings" onClick={() => setTab('policy')}>
              Policy limits
            </Button>
          </>
        }
      />
      <KpiGrid>
        <Kpi
          label="Awaiting approval"
          value={n(s?.pending_count)}
          sub={s?.pending_minor != null ? m(s.pending_minor) : undefined}
        />
        <Kpi label="Flagged" value={n(s?.flagged_count)} sub="policy or duplicates" />
        <Kpi label="Approved, unpaid" value={m(s?.approved_unpaid_minor)} />
        <Kpi
          label="Paid this month"
          value={m(s?.paid_month_minor)}
          sub={s?.paid_month_count != null ? `${s.paid_month_count} claims` : undefined}
        />
      </KpiGrid>
      <TabBar
        label="Expense sections"
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'queue', label: 'Approval queue' },
          { id: 'stats', label: 'Stats' },
          { id: 'policy', label: 'Policy limits' },
          { id: 'categories', label: 'Categories' },
        ]}
      />
      <TabPanel id="queue" active={tab}>
        <QueuePanel />
      </TabPanel>
      <TabPanel id="stats" active={tab}>
        <StatsPanel />
      </TabPanel>
      <TabPanel id="policy" active={tab}>
        <PolicyPanel />
      </TabPanel>
      <TabPanel id="categories" active={tab}>
        <CategoriesPanel />
      </TabPanel>
    </div>
  );
}
