'use client';

import { useState } from 'react';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { FilterBar, SearchInput } from '@/components/ui/FilterBar';
import { LoadMore } from '@/components/ui/Pagination';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatDate } from '@/lib/format';
import { useProfiles } from '@/features/admin-payroll/hooks';
import type { PayProfile } from '@/features/admin-payroll/schemas';
import { useDebouncedValue } from '@/features/workflow/hooks';
import { QueryState } from '@/components/admin/workflow/QueryState';

/** What payroll would pay today, and a pending change when the account is on hold. */
export function bankSummary(
  p: Pick<PayProfile, 'bank_account' | 'bank_on_hold' | 'bank_effective_from' | 'pending_bank'>,
): {
  paying: string;
  pending: string | null;
} {
  const paying = p.bank_account || '';
  const eff = p.pending_bank?.effective_from ?? p.bank_effective_from;
  const pending =
    p.bank_on_hold || p.pending_bank
      ? `Change pending until ${eff ? formatDate(eff) : 'it takes effect'}; ${
          paying ? `payroll still pays ${paying}` : 'no account can be paid yet'
        }`
      : null;
  return { paying, pending };
}

export function ProfilesPanel() {
  const [q, setQ] = useState('');
  const dq = useDebouncedValue(q, 300);
  const profiles = useProfiles(dq);
  const rows = profiles.data?.pages.flatMap((p) => p.data) ?? [];
  return (
    <Panel
      title="Pay profiles"
      description="The bank account shown is the one payroll would pay today. A changed account waits 3 working days."
    >
      <FilterBar className="mb-4">
        <SearchInput value={q} onChange={setQ} placeholder="Search employees" label="Search pay profiles" />
      </FilterBar>
      <QueryState
        query={profiles}
        isEmpty={rows.length === 0}
        empty={{ title: dq ? 'No pay profile matches that search' : 'No pay profiles yet' }}
      >
        <div data-testid="list-pay-profiles">
          <Table caption="Pay profiles" minWidth={820} maxHeight={560}>
            <THead>
              <tr>
                <Th>Employee</Th>
                <Th>Pay group</Th>
                <Th>Bank</Th>
                <Th>Paying account</Th>
                <Th>Bank status</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((p) => {
                const b = bankSummary(p);
                return (
                  <Tr key={p.id} data-testid="row-pay-profile">
                    <Td>
                      <p className="font-bold">{p.employee_name}</p>
                      {p.employee_number ? <p className="text-xs text-muted">{p.employee_number}</p> : null}
                    </Td>
                    <Td>{p.pay_group_name ?? '-'}</Td>
                    <Td>{p.bank_name || '-'}</Td>
                    <Td className="font-mono" data-testid="profile-bank-account">
                      {b.paying || 'None'}
                    </Td>
                    <Td data-testid="profile-bank-status">
                      {b.pending ? (
                        <Chip kind="warn" className="!whitespace-normal">
                          {b.pending}
                        </Chip>
                      ) : b.paying ? (
                        <Chip kind="good">Ok</Chip>
                      ) : (
                        <Chip kind="bad">No bank</Chip>
                      )}
                    </Td>
                  </Tr>
                );
              })}
            </TBody>
          </Table>
        </div>
        <LoadMore
          hasMore={Boolean(profiles.hasNextPage)}
          loading={profiles.isFetchingNextPage}
          onLoad={() => profiles.fetchNextPage()}
        />
      </QueryState>
    </Panel>
  );
}
