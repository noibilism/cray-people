'use client';

import { Panel } from '@/components/ui/Card';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useStatutory } from '@/features/admin-payroll/hooks';
import { formatMoney } from '@/lib/format';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { useDefaultCurrency } from '@/features/workflow/hooks';

const rate = (r: number | null | undefined) => (r === null || r === undefined ? '-' : `${r}%`);

/** Read-only statutory configuration (PAYE bands, pension, NHF, NSITF and similar). */
export function StatutoryPanel() {
  const q = useStatutory();
  const rows = q.data?.data ?? [];
  const cur = useDefaultCurrency();
  return (
    <Panel
      title="Statutory configuration"
      description="Rates and caps used by the calculation. Changes ship with a platform update, not from this screen."
    >
      <QueryState query={q} isEmpty={rows.length === 0} empty={{ title: 'No statutory items configured' }}>
        <div data-testid="statutory-table">
          <Table caption="Statutory configuration" minWidth={720}>
            <THead>
              <tr>
                <Th>Item</Th>
                <Th>Country</Th>
                <Th align="right">Employee rate</Th>
                <Th align="right">Employer rate</Th>
                <Th align="right">Cap</Th>
                <Th>Due</Th>
                <Th>Notes</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((r) => (
                <Tr key={r.code ?? r.name} data-testid="row-statutory">
                  <Td className="font-bold">{r.name}</Td>
                  <Td>{r.country ?? '-'}</Td>
                  <Td align="right">{rate(r.employee_rate)}</Td>
                  <Td align="right">{rate(r.employer_rate)}</Td>
                  <Td align="right">
                    {r.cap_minor == null ? '-' : formatMoney(r.cap_minor, r.currency ?? cur)}
                  </Td>
                  <Td>{r.due_day ?? '-'}</Td>
                  <Td className="text-muted">{r.description ?? ''}</Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      </QueryState>
    </Panel>
  );
}
