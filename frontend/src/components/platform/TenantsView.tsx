'use client';

import Link from 'next/link';
import { useState } from 'react';
import { TenantStatusChip } from './TenantStatus';
import { Button, ButtonLink } from '@/components/ui/Button';
import { ImpersonateDialog } from './Impersonate';
import { PageHeader, Card } from '@/components/ui/Card';
import { ErrorState } from '@/components/ui/EmptyState';
import { EmptyState } from '@/components/ui/EmptyState';
import { FilterBar, FilterChip, SearchInput, useDebounced } from '@/components/ui/FilterBar';
import { Select } from '@/components/ui/Form';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { Pagination } from '@/components/ui/Pagination';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { Avatar } from '@/components/ui/Avatar';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate, formatNumber } from '@/lib/format';
import { useTenants } from '@/lib/platform/queries';

const STATUSES = [
  { value: '', label: 'All' },
  { value: 'active', label: 'Active' },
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
  const [impersonating, setImpersonating] = useState<{ id: string; name: string; slug: string } | null>(null);

  return (
    <div data-testid="page-platform-tenants" className="space-y-5">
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
        <Kpi
          label="Support access"
          value={formatNumber(list.filter((t) => t.impersonation_allowed).length)}
          sub="tenants that allow read-only support"
        />
      </KpiGrid>

      <FilterBar>
        <SearchInput
          value={q}
          onChange={(v) => {
            setQ(v);
            setPage(1);
          }}
          placeholder="Search by name or slug"
          data-testid="search-tenants"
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
          <Table data-testid="list-tenants" caption="Tenants" minWidth={820}>
            <THead>
              <tr>
                <Th>Tenant</Th>
                <Th>Status</Th>
                <Th>Plan</Th>
                <Th align="right">Employee limit</Th>
                <Th>Created</Th>
                <Th>
                  <span className="sr-only">Actions</span>
                </Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((t) => (
                <Tr key={t.id} data-testid="row-tenants">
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
                  <Td align="right">
                    {t.limits.max_employees ? formatNumber(t.limits.max_employees) : 'Unlimited'}
                  </Td>
                  <Td className="text-muted">{formatDate(t.created_at)}</Td>
                  <Td align="right">
                    <Button
                      size="sm"
                      variant="ghost"
                      icon="eye"
                      disabled={!t.impersonation_allowed || t.status !== 'active'}
                      title={
                        t.impersonation_allowed
                          ? undefined
                          : 'The tenant owners have not allowed support access'
                      }
                      onClick={() => setImpersonating({ id: t.id, name: t.name, slug: t.slug })}
                      data-testid="btn-impersonate"
                    >
                      Support session
                    </Button>
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
          <Pagination page={page} pageSize={PAGE} total={total} onChange={setPage} />
        </>
      )}
      <ImpersonateDialog tenant={impersonating} onClose={() => setImpersonating(null)} />
    </div>
  );
}
