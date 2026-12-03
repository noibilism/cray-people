'use client';

import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatMoney } from '@/lib/format';
import { useVariance } from '@/features/admin-payroll/hooks';
import { VARIANCE_FLAG_PCT } from '@/features/admin-payroll/schemas';
import { QueryState } from '@/components/admin/workflow/QueryState';

const pctText = (v: number | null | undefined) =>
  v === null || v === undefined ? '-' : `${v > 0 ? '+' : ''}${v.toFixed(1)}%`;

/** Net pay against the previous run. Large movements are flagged for an explanation. */
export function VariancePanel({
  runId,
  currency,
  calculated,
}: {
  runId: string;
  currency: string;
  calculated: boolean;
}) {
  const q = useVariance(runId, calculated);
  const rows = q.data?.data ?? [];
  const flagged = rows.filter((r) => Math.abs(r.delta_pct ?? 0) >= VARIANCE_FLAG_PCT);
  if (!calculated)
    return (
      <Panel title="Variance against last month">
        <p className="rounded-xl bg-page px-4 py-8 text-center text-sm text-muted">
          The variance report is available once the run is calculated.
        </p>
      </Panel>
    );
  return (
    <Panel
      title="Variance against last month"
      description={`Movements of ${VARIANCE_FLAG_PCT}% or more in net pay need an explanation before approval.`}
      actions={
        flagged.length ? (
          <Chip kind="warn">{flagged.length} flagged</Chip>
        ) : (
          <Chip kind="good">Nothing flagged</Chip>
        )
      }
    >
      <QueryState
        query={q}
        isEmpty={rows.length === 0}
        empty={{ title: 'No variance to show', description: 'There is no earlier run to compare with.' }}
      >
        <Table caption="Net pay variance by employee" minWidth={720}>
          <THead>
            <tr>
              <Th>Employee</Th>
              <Th align="right">Last month net</Th>
              <Th align="right">This run net</Th>
              <Th align="right">Change</Th>
              <Th align="right">Change %</Th>
              <Th>Reason</Th>
            </tr>
          </THead>
          <TBody>
            {rows.map((r) => {
              const flag = Math.abs(r.delta_pct ?? 0) >= VARIANCE_FLAG_PCT;
              return (
                <Tr key={r.employee_id ?? r.employee_name} data-testid="row-variance">
                  <Td className="font-bold">{r.employee_name}</Td>
                  <Td align="right">{formatMoney(r.previous_net_minor, currency)}</Td>
                  <Td align="right">{formatMoney(r.net_minor, currency)}</Td>
                  <Td align="right">{formatMoney(r.delta_minor, currency)}</Td>
                  <Td align="right">
                    {flag ? <Chip kind="warn">{pctText(r.delta_pct)}</Chip> : pctText(r.delta_pct)}
                  </Td>
                  <Td className="text-muted">{r.reason ?? (flag ? 'Needs an explanation' : '')}</Td>
                </Tr>
              );
            })}
          </TBody>
        </Table>
      </QueryState>
    </Panel>
  );
}
