'use client';

import Link from 'next/link';
import { useState } from 'react';
import { TenantStatusChip } from './TenantStatus';
import { ButtonLink } from '@/components/ui/Button';
import { PageHeader, Card } from '@/components/ui/Card';
import { ErrorState } from '@/components/ui/EmptyState';
import { EmptyState } from '@/components/ui/EmptyState';
import { FilterBar, FilterChip, SearchInput, useDebounced } from '@/components/ui/FilterBar';
import { Select } from '@/components/ui/Form';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { Pagination } from '@/components/ui/Pagination';
import { Progress } from '@/components/ui/Progress';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { Avatar } from '@/components/ui/Avatar';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatNumber, formatRelative } from '@/lib/format';
import { useTenants } from '@/lib/platform/queries';

const STATUSES = [
  { value: '', label: 'All' },
  { value: 'active', label: 'Active' },
  { value: 'trial', label: 'Trial' },
  { value: 'suspended', label: 'Suspended' },
  { value: 'pending_deletion', label: 'Pending deletion' },
];
const PAGE = 25;

export function TenantsView() {
  const [q, setQ] = useState('');
  const [status, setStatus] = useState('');
  const [page, setPage] = useState(1);
  const dq = useDebounced(q);
  const query = useTenants({ q: dq || undefined, status: status || undefined, page, limit: PAGE });
  const rows = query.data?.data ?? [];
  const total = query.data?.page.total ?? rows.length;

  const all = useTenants({ limit: 100 });
  const list = all.data?.data ?? [];
  const sum = (f: (t: (typeof list)[number]) => number | null | undefined) =>
    list.reduce((a, t) => a + (f(t) ?? 0), 0);

  return (
    <div className="space-y-5">
      <PageHeader
        title="Tenants"
        description="Every company on the platform. Usage numbers only, never HR contents."
        actions={
          <ButtonLink href="/platform/tenants/new" icon="plus">
            Create tenant
          </ButtonLink>
        }
      />
      <KpiGrid>
        <Kpi
          label="Tenants"
          value={formatNumber(all.data?.page.total ?? list.length)}
          sub="on the platform"
        />
        <Kpi
          label="Active"
          value={formatNumber(list.filter((t) => t.status === 'active').length)}
          sub="serving users"
          color="#2FA36B"
        />
        <Kpi
          label="Suspended or closing"
          value={formatNumber(
            list.filter((t) => t.status === 'suspended' || t.status === 'pending_deletion').length,
          )}
          sub="need attention"
          color="#F76C6C"
        />
        <Kpi label="Employees" value={formatNumber(sum((t) => t.employees))} sub="across all tenants" />
      </KpiGrid>

      <FilterBar>
        <SearchInput
          value={q}
          onChange={(v) => {
            setQ(v);
            setPage(1);
          }}
          placeholder="Search by name or slug"
        />
        <div className="hidden flex-wrap gap-2 md:flex" role="group" aria-label="Status filter">
          {STATUSES.map((s) => (
            <FilterChip
              key={s.value}
              active={status === s.value}
              onClick={() => {
                setStatus(s.value);
                setPage(1);
              }}
            >
              {s.label}
            </FilterChip>
          ))}
        </div>
        <div className="w-44 md:hidden">
          <Select
            aria-label="Status"
            value={status}
            onChange={(e) => {
              setStatus(e.target.value);
              setPage(1);
            }}
          >
            {STATUSES.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </Select>
        </div>
      </FilterBar>

      {query.isLoading ? (
        <SkeletonRows rows={6} />
      ) : query.isError ? (
        <Card>
          <ErrorState
            message={errorMessage(query.error)}
            requestId={isApiError(query.error) ? query.error.requestId : undefined}
            onRetry={() => query.refetch()}
          />
        </Card>
      ) : rows.length === 0 ? (
        <Card>
          <EmptyState
            icon="building"
            title="No tenants found"
            description="Change the filters or create the first tenant."
            action={
              <ButtonLink href="/platform/tenants/new" icon="plus">
                Create tenant
              </ButtonLink>
            }
          />
        </Card>
      ) : (
        <>
          <Table caption="Tenants" minWidth={820}>
            <THead>
              <tr>
                <Th>Tenant</Th>
                <Th>Status</Th>
                <Th>Plan</Th>
                <Th>Employees</Th>
                <Th align="right">Entities</Th>
                <Th>Last activity</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((t) => {
                const max = t.limits.max_employees ?? null;
                return (
                  <Tr key={t.id}>
                    <Td>
                      <Link
                        href={`/platform/tenants/${t.id}`}
                        className="flex items-center gap-3 hover:underline"
                      >
                        <Avatar name={t.name} size={36} />
                        <span className="min-w-0">
                          <span className="block truncate text-sm font-bold">{t.name}</span>
                          <span className="block truncate font-mono text-xs text-muted">{t.slug}</span>
                        </span>
                      </Link>
                    </Td>
                    <Td>
                      <TenantStatusChip status={t.status} />
                    </Td>
                    <Td className="capitalize">{t.plan}</Td>
                    <Td className="w-56">
                      <div className="flex items-center gap-3">
                        <span className="w-16 text-sm font-bold tabular-nums">
                          {formatNumber(t.employees ?? 0)}
                          {max ? (
                            <span className="font-normal text-muted"> / {formatNumber(max)}</span>
                          ) : null}
                        </span>
                        {max ? (
                          <Progress
                            label={`${t.name} employees against limit`}
                            value={t.employees ?? 0}
                            max={max}
                            color={(t.employees ?? 0) / max > 0.9 ? '#F76C6C' : '#1E498F'}
                            className="flex-1"
                          />
                        ) : null}
                      </div>
                    </Td>
                    <Td align="right">{t.entities ?? '-'}</Td>
                    <Td className="text-muted">
                      {t.last_activity_at ? formatRelative(t.last_activity_at) : 'Never'}
                    </Td>
                  </Tr>
                );
              })}
            </TBody>
          </Table>
          <Pagination page={page} pageSize={PAGE} total={total} onChange={setPage} />
        </>
      )}
    </div>
  );
}
