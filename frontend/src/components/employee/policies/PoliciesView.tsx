'use client';

import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { useMemo, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { Chip, type ChipKind } from '@/components/ui/Chip';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { FilterBar, useDebounced } from '@/components/ui/FilterBar';
import { Select } from '@/components/ui/Form';
import { Icon } from '@/components/ui/Icon';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { TBody, THead, Table, Td, Th, Tr } from '@/components/ui/Table';
import { useToast } from '@/components/ui/Toast';
import { cn } from '@/lib/cn';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useAcknowledge, usePolicies, usePolicy } from '@/features/policies/hooks';
import type { PolicyState } from '@/features/policies/schemas';
import { safeUrl, useIsPhone } from '@/features/shared';
import { SearchBox } from '../search/SearchBox';

const STATE: Record<PolicyState, { label: string; kind: ChipKind }> = {
  acknowledged: { label: 'Acknowledged', kind: 'good' },
  pending: { label: 'Pending signature', kind: 'warn' },
  none: { label: 'No action needed', kind: 'neutral' },
};

export function PolicyStatus({ state }: { state: PolicyState }) {
  const s = STATE[state];
  return (
    <span data-testid="status-policy">
      <Chip kind={s.kind}>{s.label}</Chip>
    </span>
  );
}

function PoliciesList() {
  const router = useRouter();
  const phone = useIsPhone();
  const [q, setQ] = useState('');
  const [category, setCategory] = useState('');
  const [onlyPending, setOnlyPending] = useState(false);
  const dq = useDebounced(q, 300);
  const query = usePolicies({ q: dq, category });
  const all = useMemo(() => query.data?.data ?? [], [query.data]);
  const rows = onlyPending ? all.filter((p) => p.state === 'pending') : all;

  const categories = useMemo(() => {
    const m = new Map<string, number>();
    for (const p of all) if (p.category) m.set(p.category, (m.get(p.category) ?? 0) + 1);
    return [...m.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [all]);
  const pending = all.filter((p) => p.state === 'pending');
  const open = (id: string) => router.push(`/policies?doc=${encodeURIComponent(id)}`);
  const filtered = Boolean(dq.trim() || category || onlyPending);

  return (
    <div data-testid="page-policies" className="space-y-5">
      <PageHeader
        title="Policies and docs"
        description="The single place for company policy, guides and forms"
      />

      {categories.length > 0 && !category ? (
        <ul aria-label="Categories" className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
          {categories.map(([c, n]) => (
            <li key={c}>
              <button
                type="button"
                data-testid="category-tile"
                onClick={() => setCategory(c)}
                className="flex min-h-[72px] w-full flex-col items-start justify-center gap-0.5 rounded-xl border border-line bg-white px-4 py-3 text-left shadow-card hover:bg-tint"
              >
                <span className="text-sm font-extrabold">{c}</span>
                <span className="text-xs text-muted">
                  {n} {n === 1 ? 'document' : 'documents'}
                </span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}

      <div className="grid items-start gap-5 xl:grid-cols-[minmax(0,1fr)_320px]">
        <div className="min-w-0 space-y-4">
          <FilterBar>
            <SearchBox
              testId="search-policies"
              value={q}
              onChange={setQ}
              placeholder="Search policies and docs"
              label="Search policies"
              className="w-full flex-1 sm:w-auto"
            />
            <Select
              data-testid="filter-category"
              aria-label="Category"
              value={category}
              onChange={(e) => setCategory(e.target.value)}
              className="w-full sm:w-52"
            >
              <option value="">Category: all</option>
              {categories.map(([c]) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </Select>
            <Button
              variant={onlyPending ? 'primary' : 'outline'}
              aria-pressed={onlyPending}
              data-testid="filter-to-sign"
              onClick={() => setOnlyPending((v) => !v)}
            >
              To sign
            </Button>
          </FilterBar>

          {query.isLoading ? (
            <Card>
              <SkeletonRows rows={5} />
            </Card>
          ) : query.isError ? (
            <Card padded={false}>
              <ErrorState
                message={isApiError(query.error) ? query.error.message : errorMessage(query.error)}
                requestId={isApiError(query.error) ? query.error.requestId : undefined}
                onRetry={() => query.refetch()}
              />
            </Card>
          ) : rows.length === 0 ? (
            <Card padded={false}>
              <EmptyState
                icon="lib"
                title={filtered ? 'No documents match' : 'No policies published yet'}
                description={
                  filtered
                    ? 'Try a different search or clear the filters.'
                    : 'Documents your company publishes will appear here.'
                }
              />
            </Card>
          ) : phone ? (
            <ul data-testid="list-policies" aria-label="Policies" className="space-y-2.5">
              {rows.map((p) => (
                <li key={p.id} data-testid="row-policies">
                  <button
                    type="button"
                    onClick={() => open(p.id)}
                    className="flex min-h-[64px] w-full flex-col items-start gap-1.5 rounded-xl border border-line bg-white p-3.5 text-left"
                  >
                    <span className="text-sm font-extrabold">{p.title}</span>
                    <span className="text-xs text-muted">
                      {[
                        p.owner,
                        p.version ? `v${p.version}` : null,
                        p.updated_at ? formatDate(p.updated_at) : null,
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </span>
                    <PolicyStatus state={p.state} />
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <div data-testid="list-policies">
              <Table caption="Policies and documents" minWidth={680}>
                <THead>
                  <tr>
                    <Th>Document</Th>
                    <Th>Owner</Th>
                    <Th>Version</Th>
                    <Th>Updated</Th>
                    <Th>Your status</Th>
                  </tr>
                </THead>
                <TBody>
                  {rows.map((p) => (
                    <Tr key={p.id} interactive data-testid="row-policies" onClick={() => open(p.id)}>
                      <Td>
                        <Link
                          href={`/policies?doc=${encodeURIComponent(p.id)}`}
                          onClick={(e) => e.stopPropagation()}
                          className="font-bold hover:text-royal hover:underline"
                        >
                          {p.title}
                        </Link>
                      </Td>
                      <Td>{p.owner ?? ''}</Td>
                      <Td>{p.version ? `v${p.version}` : ''}</Td>
                      <Td>{p.updated_at ? formatDate(p.updated_at) : ''}</Td>
                      <Td>
                        <PolicyStatus state={p.state} />
                      </Td>
                    </Tr>
                  ))}
                </TBody>
              </Table>
            </div>
          )}
        </div>

        <Panel
          title="Waiting for your signature"
          headingLevel={3}
          actions={pending.length ? <Chip kind="warn">{pending.length}</Chip> : null}
        >
          {query.isLoading ? (
            <SkeletonRows rows={2} />
          ) : pending.length === 0 ? (
            <p className="text-sm text-muted">You have signed everything that is due.</p>
          ) : (
            <ul data-testid="to-sign" className="divide-y divide-soft">
              {pending.map((p) => (
                <li key={p.id} className="flex items-center gap-3 py-2.5">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-bold">{p.title}</span>
                    {p.due_date ? (
                      <span className="block text-xs text-muted">Due {formatDate(p.due_date)}</span>
                    ) : null}
                  </span>
                  <Button size="sm" variant="outline" onClick={() => open(p.id)}>
                    Read
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </Panel>
      </div>
    </div>
  );
}

function PolicyReader({ id }: { id: string }) {
  const toast = useToast();
  const q = usePolicy(id);
  const ack = useAcknowledge((e) => toast.error('Could not record your acknowledgement', errorMessage(e)));
  const p = q.data;
  const file = safeUrl(p?.file_url);

  return (
    <div data-testid="page-policies-reader" className="space-y-5">
      <PageHeader
        title={p?.title ?? 'Policy'}
        description={
          p ? [p.category, p.owner ? `Owner: ${p.owner}` : null].filter(Boolean).join(' · ') : undefined
        }
        actions={
          <Link
            href="/policies"
            className="inline-flex h-10 items-center gap-2 rounded-ctl border border-[#D5E2F5] bg-white px-4 text-sm font-bold shadow-card hover:bg-tint"
          >
            <Icon name="chevronLeft" size={16} /> All policies
          </Link>
        }
      />
      {q.isLoading ? (
        <Card>
          <SkeletonRows rows={6} />
        </Card>
      ) : q.isError ? (
        <Card padded={false}>
          {isApiError(q.error) && q.error.status === 404 ? (
            <EmptyState
              icon="lib"
              title="This policy is not available"
              description="It may have been withdrawn or you may not have access."
            />
          ) : (
            <ErrorState
              message={isApiError(q.error) ? q.error.message : errorMessage(q.error)}
              requestId={isApiError(q.error) ? q.error.requestId : undefined}
              onRetry={() => q.refetch()}
            />
          )}
        </Card>
      ) : p ? (
        <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_320px]">
          <Card className="min-w-0">
            <div className="mb-4 flex flex-wrap items-center gap-2.5">
              <PolicyStatus state={p.state} />
              {p.version ? <Chip kind="info">Version {p.version}</Chip> : null}
              {p.updated_at ? (
                <span className="text-[13px] text-muted">Updated {formatDate(p.updated_at)}</span>
              ) : null}
            </div>
            <div data-testid="policy-body" className="space-y-3 text-[15px] leading-relaxed">
              {(p.body ?? p.summary ?? '')
                .split(/\n{2,}/)
                .filter(Boolean)
                .map((para, i) => (
                  <p key={i} className="whitespace-pre-wrap break-words">
                    {para}
                  </p>
                ))}
              {!p.body && !p.summary ? (
                <p className="text-muted">The text of this policy is attached as a file.</p>
              ) : null}
            </div>
            {file ? (
              <a
                href={file}
                target="_blank"
                rel="noopener noreferrer"
                className="mt-4 inline-flex h-10 items-center gap-2 rounded-ctl border border-[#D5E2F5] bg-white px-4 text-sm font-bold shadow-card hover:bg-tint"
              >
                <Icon name="dl" size={16} /> {p.file_name ?? 'Download the document'}
              </a>
            ) : null}
            {p.requires_acknowledgement ? (
              <div className="mt-6 flex flex-wrap items-center gap-3 border-t border-line pt-4">
                {p.state === 'acknowledged' ? (
                  <p className="text-sm font-semibold text-good">
                    You acknowledged this policy
                    {p.acknowledged_at ? ` on ${formatDate(p.acknowledged_at)}` : ''}.
                  </p>
                ) : (
                  <>
                    <Button
                      data-testid="btn-acknowledge"
                      icon="check"
                      loading={ack.isPending}
                      onClick={() =>
                        ack.mutate(p.id, { onSuccess: () => toast.success('Policy acknowledged', p.title) })
                      }
                    >
                      Acknowledge
                    </Button>
                    <p className="text-[13px] text-muted">
                      By acknowledging you confirm you have read and understood this policy.
                    </p>
                  </>
                )}
              </div>
            ) : null}
          </Card>
          <Panel title="Versions" headingLevel={3}>
            {p.versions.length === 0 ? (
              <p className="text-sm text-muted">
                {p.version
                  ? `Version ${p.version} is the first published version.`
                  : 'No version history yet.'}
              </p>
            ) : (
              <ol data-testid="policy-versions" className="space-y-3">
                {p.versions.map((v) => (
                  <li
                    key={v.version}
                    className={cn(
                      'rounded-xl border px-3 py-2.5',
                      v.version === p.version ? 'border-royal bg-tint' : 'border-line',
                    )}
                  >
                    <p className="text-sm font-extrabold">
                      v{v.version}
                      {v.version === p.version ? (
                        <span className="ml-2 text-xs font-bold text-royal">Current</span>
                      ) : null}
                    </p>
                    {v.published_at ? (
                      <p className="text-xs text-muted">{formatDate(v.published_at)}</p>
                    ) : null}
                    {v.summary ? <p className="mt-1 text-[13px]">{v.summary}</p> : null}
                  </li>
                ))}
              </ol>
            )}
          </Panel>
        </div>
      ) : null}
    </div>
  );
}

/** `/policies` shows the list; `/policies?doc=<id>` shows the reader. */
export function PoliciesView() {
  const doc = useSearchParams().get('doc');
  return doc ? <PolicyReader id={doc} /> : <PoliciesList />;
}
