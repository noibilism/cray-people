'use client';

import { useState } from 'react';
import { Card, PageHeader } from '@/components/ui/Card';
import { Chip } from '@/components/ui/Chip';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { FilterBar, SearchInput, useDebounced } from '@/components/ui/FilterBar';
import { Pagination } from '@/components/ui/Pagination';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { errorMessage } from '@/lib/errors';
import { formatDateTime } from '@/lib/format';
import { useAudit } from '@/lib/platform/queries';

const PAGE = 50;

export function AuditView() {
  const [q, setQ] = useState('');
  const [page, setPage] = useState(1);
  const dq = useDebounced(q);
  const query = useAudit({ q: dq || undefined, page, limit: PAGE });
  const rows = query.data?.data ?? [];
  return (
    <div className="space-y-5">
      <PageHeader
        title="Platform audit"
        description="Append-only record of every action taken in the platform console."
      />
      <FilterBar>
        <SearchInput
          value={q}
          onChange={(v) => {
            setQ(v);
            setPage(1);
          }}
          placeholder="Search actor, action or tenant"
        />
      </FilterBar>
      {query.isLoading ? (
        <SkeletonRows rows={8} />
      ) : query.isError ? (
        <Card>
          <ErrorState message={errorMessage(query.error)} onRetry={() => query.refetch()} />
        </Card>
      ) : rows.length === 0 ? (
        <Card>
          <EmptyState icon="shield" title="No audit events match" />
        </Card>
      ) : (
        <>
          <Table caption="Platform audit events" minWidth={860} maxHeight="70vh">
            <THead>
              <tr>
                <Th>When</Th>
                <Th>Actor</Th>
                <Th>Action</Th>
                <Th>Tenant</Th>
                <Th>IP</Th>
                <Th>Result</Th>
                <Th>Request</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((e) => (
                <Tr key={e.id}>
                  <Td className="whitespace-nowrap text-muted">{formatDateTime(e.at)}</Td>
                  <Td className="font-semibold">{e.actor}</Td>
                  <Td className="font-mono text-xs">{e.action}</Td>
                  <Td>{e.tenant ?? '-'}</Td>
                  <Td className="font-mono text-xs text-muted">{e.ip ?? '-'}</Td>
                  <Td>
                    <Chip kind={!e.result || e.result === 'success' ? 'good' : 'bad'}>
                      {e.result ?? 'success'}
                    </Chip>
                  </Td>
                  <Td className="font-mono text-xs text-faint">{e.request_id ?? '-'}</Td>
                </Tr>
              ))}
            </TBody>
          </Table>
          <Pagination
            page={page}
            pageSize={PAGE}
            total={query.data?.page.total ?? rows.length}
            onChange={setPage}
          />
        </>
      )}
    </div>
  );
}
