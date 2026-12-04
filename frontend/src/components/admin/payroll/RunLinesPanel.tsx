'use client';

import { useState } from 'react';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { SearchInput, FilterBar } from '@/components/ui/FilterBar';
import { LoadMore } from '@/components/ui/Pagination';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatMoney } from '@/lib/format';
import { useRunLines } from '@/features/admin-payroll/hooks';
import { bankStatusMeta, type RunLine } from '@/features/admin-payroll/schemas';
import { useDebouncedValue } from '@/features/workflow/hooks';
import { QueryState } from '@/components/admin/workflow/QueryState';

function BankStatus({ line }: { line: RunLine }) {
  const b = bankStatusMeta(line);
  return <Chip kind={b.kind}>{b.label}</Chip>;
}

/** Review by employee: one row per payslip line, searchable, loaded 50 at a time. */
export function RunLinesPanel({
  runId,
  currency,
  calculated,
}: {
  runId: string;
  currency: string;
  calculated: boolean;
}) {
  const [q, setQ] = useState('');
  const dq = useDebouncedValue(q, 300);
  const lines = useRunLines(runId, dq, calculated);
  const rows = lines.data?.pages.flatMap((p) => p.data) ?? [];
  const m = (v: number | null | undefined) => formatMoney(v, currency);

  if (!calculated)
    return (
      <Panel title="Review by employee">
        <p className="rounded-xl bg-page px-4 py-8 text-center text-sm text-muted">
          Calculate the run to see one line per employee.
        </p>
      </Panel>
    );

  return (
    <Panel
      title="Review by employee"
      description="Amounts are in the run currency. Search by name or department."
    >
      <FilterBar className="mb-4">
        <SearchInput value={q} onChange={setQ} placeholder="Search employees" label="Search employees" />
      </FilterBar>
      <QueryState
        query={lines}
        isEmpty={rows.length === 0}
        empty={{ title: dq ? 'No employee matches that search' : 'No lines in this run' }}
      >
        <div data-testid="list-run-lines">
          <Table caption="Payroll lines by employee" minWidth={1460} maxHeight={560}>
            <THead>
              <tr>
                <Th>Employee</Th>
                <Th align="right">Basic</Th>
                <Th align="right">Allowances</Th>
                <Th align="right">Bonus</Th>
                <Th align="right">Gross</Th>
                <Th align="right">PAYE</Th>
                <Th align="right">Pension</Th>
                <Th align="right">NHF and other</Th>
                <Th align="right">Loans and deductions</Th>
                <Th align="right">Net</Th>
                <Th align="right">Employer cost</Th>
                <Th>Against last month</Th>
                <Th>Bank status</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((l) => (
                <Tr
                  key={l.id}
                  data-testid="row-run-line"
                  data-bank-status={l.bank_status ?? 'ok'}
                  data-excluded={l.excluded_from_payment ? 'true' : undefined}
                >
                  <Td>
                    <p className="font-bold">{l.employee_name}</p>
                    {l.department_path || l.department ? <p className="text-xs text-muted">{l.department_path || l.department}</p> : null}
                  </Td>
                  <Td align="right">{m(l.basic_minor)}</Td>
                  <Td align="right">{m(l.allowances_minor)}</Td>
                  <Td align="right">{m(l.bonus_minor)}</Td>
                  <Td align="right" className="font-bold">
                    {m(l.gross_minor)}
                  </Td>
                  <Td align="right">{m(l.tax_minor)}</Td>
                  <Td align="right">{m(l.pension_employee_minor)}</Td>
                  <Td align="right">{m((l.nhf_minor ?? 0) + (l.statutory_other_minor ?? 0))}</Td>
                  <Td align="right">{m((l.loans_minor ?? 0) + (l.other_deductions_minor ?? 0))}</Td>
                  <Td align="right" className="font-extrabold">
                    {m(l.net_minor)}
                  </Td>
                  <Td align="right">{m(l.employer_cost_minor)}</Td>
                  <Td>
                    {l.change_note ? (
                      <Chip kind="warn">{l.change_note}</Chip>
                    ) : (
                      <span className="text-muted">No change</span>
                    )}
                  </Td>
                  <Td data-testid="cell-bank-status">
                    <BankStatus line={l} />
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
        <LoadMore
          hasMore={Boolean(lines.hasNextPage)}
          loading={lines.isFetchingNextPage}
          onLoad={() => lines.fetchNextPage()}
        />
      </QueryState>
    </Panel>
  );
}
