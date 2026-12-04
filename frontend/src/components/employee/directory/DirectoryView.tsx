'use client';

import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useMemo, useState } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { FilterBar, useDebounced } from '@/components/ui/FilterBar';
import { SearchableSelect } from '@/components/ui/SearchableSelect';
import { Icon } from '@/components/ui/Icon';
import { LoadMore } from '@/components/ui/Pagination';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { TBody, THead, Table, Td, Th, Tr } from '@/components/ui/Table';
import { cn } from '@/lib/cn';
import { errorMessage, isApiError } from '@/lib/errors';
import { useDirectory } from '@/features/directory/hooks';
import type { DirectoryFacetOption, DirectoryPerson } from '@/features/directory/schemas';
import { useIsPhone } from '@/features/shared';
import { SearchBox } from '../search/SearchBox';
import { OrgChart } from './OrgChart';
import { PersonDrawer } from './PersonDrawer';

type Mode = 'people' | 'org';
type Layout = 'table' | 'cards';

const uniq = (rows: (string | null)[]): DirectoryFacetOption[] =>
  [...new Set(rows.filter((r): r is string => Boolean(r)))].sort().map((v) => ({ value: v, label: v }));

function PersonRow({ p, onOpen }: { p: DirectoryPerson; onOpen: (id: string) => void }) {
  return (
    <Tr interactive data-testid="row-directory" onClick={() => onOpen(p.id)}>
      <Td>
        <div className="flex items-center gap-3">
          <Avatar name={p.name} src={p.avatar_url} size={36} />
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onOpen(p.id);
            }}
            className="text-left"
            aria-label={`Open profile of ${p.name}`}
          >
            <span className="block text-sm font-bold">{p.name}</span>
            <span className="block text-xs text-muted">{p.title}</span>
          </button>
        </div>
      </Td>
      <Td>{p.department_path ?? p.department ?? ''}</Td>
      <Td>{p.location ?? ''}</Td>
      <Td>{p.entity ?? ''}</Td>
    </Tr>
  );
}

function PersonCard({
  p,
  onOpen,
  compact,
}: {
  p: DirectoryPerson;
  onOpen: (id: string) => void;
  compact: boolean;
}) {
  return (
    <li data-testid="row-directory">
      <button
        type="button"
        onClick={() => onOpen(p.id)}
        className={cn(
          'flex w-full items-center gap-3 border border-line bg-white text-left hover:bg-page',
          compact ? 'min-h-[64px] rounded-xl px-3.5 py-2.5' : 'rounded-card p-4 shadow-card',
        )}
      >
        <Avatar name={p.name} src={p.avatar_url} size={compact ? 44 : 48} />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-extrabold">{p.name}</span>
          <span className="block truncate text-[13px] text-muted">
            {[p.title, p.location].filter(Boolean).join(' · ')}
          </span>
          {!compact ? (
            <span className="block truncate text-xs text-muted">
              {[p.department_path ?? p.department, p.entity].filter(Boolean).join(' · ')}
            </span>
          ) : null}
        </span>
        <Icon name="chevronRight" size={16} className="flex-none text-faint" />
      </button>
    </li>
  );
}

export function DirectoryView() {
  const router = useRouter();
  const params = useSearchParams();
  const phone = useIsPhone();
  const [q, setQ] = useState(params.get('q') ?? '');
  const [entity, setEntity] = useState('');
  const [dept, setDept] = useState('');
  const [includeSub, setIncludeSub] = useState(true);
  const [location, setLocation] = useState('');
  const [mode, setMode] = useState<Mode>('people');
  const [layout, setLayout] = useState<Layout | null>(null);
  const [selected, setSelected] = useState<string | null>(params.get('person'));
  const dq = useDebounced(q, 300);

  const query = useDirectory({ q: dq, entity, dept, location, includeDescendants: includeSub });
  const loaded = useMemo(() => query.data?.pages.flatMap((p) => p.data) ?? [], [query.data]);
  const total = query.data?.pages[0]?.page.total ?? null;

  // The server filters (the department filter is done only there: it rolls up to sub departments); matching entity and
  // location again here keeps the list right if a filter is unsupported.
  const rows = useMemo(
    () =>
      loaded.filter(
        (p) =>
          (!entity ||
            p.entity === entity ||
            query.data?.pages[0]?.facets?.entities?.some(
              (f) => f.value === entity && f.label === p.entity,
            )) &&
          (!location || p.location === location),
      ),
    [loaded, entity, location, query.data],
  );

  const facets = query.data?.pages[0]?.facets;
  const entities = facets?.entities?.length ? facets.entities : uniq(loaded.map((p) => p.entity));
  const depts = facets?.departments?.length ? facets.departments : uniq(loaded.map((p) => p.department));
  const locations = facets?.locations?.length ? facets.locations : uniq(loaded.map((p) => p.location));

  useEffect(() => {
    setSelected(params.get('person'));
  }, [params]);

  const open = (id: string) => setSelected(id);
  const close = () => {
    setSelected(null);
    if (params.get('person')) router.replace('/directory');
  };
  const useCards = (layout ?? (phone ? 'cards' : 'table')) === 'cards';
  const filtered = Boolean(dq.trim() || entity || dept || location);
  const subtitle =
    total !== null
      ? `${total} ${total === 1 ? 'person' : 'people'}${entities.length ? ` across ${entities.length} ${entities.length === 1 ? 'entity' : 'entities'}` : ''}`
      : 'Find anyone in the group';

  return (
    <div data-testid="page-directory" className="space-y-5">
      <PageHeader
        title="Directory"
        description={subtitle}
        actions={
          <Button
            variant={mode === 'org' ? 'primary' : 'outline'}
            icon="people"
            data-testid="btn-org-chart"
            aria-pressed={mode === 'org'}
            onClick={() => setMode((m) => (m === 'org' ? 'people' : 'org'))}
          >
            {mode === 'org' ? 'Back to people' : 'Org chart'}
          </Button>
        }
      />

      {mode === 'org' ? (
        <Panel title="Organisation chart" description="Select someone to see their profile.">
          <OrgChart onSelect={open} maxOpenDepth={2} />
        </Panel>
      ) : (
        <>
          <FilterBar
            actions={
              <div role="group" aria-label="Layout" className="hidden gap-1.5 md:flex">
                {(['table', 'cards'] as const).map((l) => (
                  <button
                    key={l}
                    type="button"
                    data-testid={`view-${l}`}
                    aria-pressed={(layout ?? 'table') === l}
                    onClick={() => setLayout(l)}
                    className={cn(
                      'h-10 rounded-ctl border px-3 text-[13px] font-bold capitalize',
                      (layout ?? 'table') === l
                        ? 'border-navy bg-navy text-white'
                        : 'border-[#D5E2F5] bg-white text-muted',
                    )}
                  >
                    {l}
                  </button>
                ))}
              </div>
            }
          >
            <SearchBox
              testId="search-directory"
              value={q}
              onChange={setQ}
              placeholder="Search by name, role or team"
              label="Search directory"
              className="w-full flex-1 sm:w-auto"
            />
            {(
              [
                ['entity', 'Entity', entity, setEntity, entities],
                ['dept', 'Department', dept, setDept, depts],
                ['location', 'Location', location, setLocation, locations],
              ] as const
            ).map(([key, label, value, set, opts]) => (
              <SearchableSelect
                key={key}
                data-testid={`filter-${key}`}
                aria-label={label}
                value={value}
                onChange={set}
                emptyLabel={`${label}: all`}
                noResultsLabel={`No matching ${label.toLowerCase()}`}
                options={opts}
                className="w-full sm:w-52"
              />
            ))}
            {dept ? (
              <label className="flex h-10 items-center gap-2 text-[13px] font-semibold">
                <input
                  type="checkbox"
                  data-testid="toggle-include-sub"
                  checked={includeSub}
                  onChange={(e) => setIncludeSub(e.target.checked)}
                />
                Include sub departments
              </label>
            ) : null}
          </FilterBar>

          {query.isLoading ? (
            <Card>
              <SkeletonRows rows={6} />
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
                icon="people"
                title={filtered ? 'No one matches those filters' : 'No people to show yet'}
                description={filtered ? 'Try a different name or clear a filter.' : undefined}
                action={
                  filtered ? (
                    <Button
                      variant="outline"
                      onClick={() => {
                        setQ('');
                        setEntity('');
                        setDept('');
                        setLocation('');
                      }}
                    >
                      Clear filters
                    </Button>
                  ) : undefined
                }
              />
            </Card>
          ) : useCards ? (
            <ul
              data-testid="list-directory"
              aria-label="People"
              className={cn('grid gap-3', phone ? 'grid-cols-1' : 'sm:grid-cols-2 xl:grid-cols-3')}
            >
              {rows.map((p) => (
                <PersonCard key={p.id} p={p} onOpen={open} compact={phone} />
              ))}
            </ul>
          ) : (
            <div data-testid="list-directory">
              <Table caption="Company directory" minWidth={720}>
                <THead>
                  <tr>
                    <Th>Person</Th>
                    <Th>Department</Th>
                    <Th>Location</Th>
                    <Th>Entity</Th>
                  </tr>
                </THead>
                <TBody>
                  {rows.map((p) => (
                    <PersonRow key={p.id} p={p} onOpen={open} />
                  ))}
                </TBody>
              </Table>
            </div>
          )}
          <LoadMore
            hasMore={Boolean(query.hasNextPage)}
            loading={query.isFetchingNextPage}
            onLoad={() => query.fetchNextPage()}
          />
        </>
      )}

      <PersonDrawer
        personId={selected}
        seed={loaded.find((p) => p.id === selected)}
        onClose={close}
        onSelect={open}
      />
    </div>
  );
}
