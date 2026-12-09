'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Checkbox, Chip, FilterBar, Pagination, SearchInput } from '@/components/ui';
import { useDebounced } from '@/components/ui/FilterBar';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { EntitySelect } from '@/components/selects';
import { Can } from '@/lib/auth/context';
import { useCareerPeople } from '@/features/career/hooks';
import { planStatusLabel, type CareerPerson } from '@/features/career/schemas';
import { MapDialog } from './CareerDialogs.lazy';

const PAGE_SIZE = 25;

export function PeoplePanel() {
  const [search, setSearch] = useState('');
  const [entity, setEntity] = useState('');
  const [unmapped, setUnmapped] = useState(false);
  const [overdueOnly, setOverdueOnly] = useState(false);
  const [page, setPage] = useState(1);
  const [picked, setPicked] = useState<Record<string, CareerPerson>>({});
  const [mapping, setMapping] = useState(false);
  const q = useDebounced(search.trim(), 300);
  const query = useCareerPeople({ q, entity, unmapped, page });
  const visible = (d: CareerPerson[]) => (overdueOnly ? d.filter((r) => r.planOverdue) : d);
  const rows = visible(query.data?.data ?? []);
  const chosen = Object.values(picked);
  const allOnPage = rows.length > 0 && rows.every((r) => picked[r.id]);

  const toggle = (p: CareerPerson, on: boolean) =>
    setPicked((s) => {
      const n = { ...s };
      if (on) n[p.id] = p;
      else delete n[p.id];
      return n;
    });
  const togglePage = (on: boolean) =>
    setPicked((s) => {
      const n = { ...s };
      for (const r of rows) {
        if (on) n[r.id] = r;
        else delete n[r.id];
      }
      return n;
    });
  const reset = () => setPage(1);

  const columns: GridColumn<CareerPerson>[] = [
    {
      key: 'select',
      header: (
        <Checkbox
          aria-label="Select everyone on this page"
          data-testid="select-all"
          label={<span className="sr-only">Select all</span>}
          checked={allOnPage}
          onChange={(e) => togglePage(e.target.checked)}
        />
      ),
      cell: (p) => (
        <Checkbox
          aria-label={`Select ${p.name}`}
          data-testid="select-row"
          label={<span className="sr-only">Select {p.name}</span>}
          checked={Boolean(picked[p.id])}
          onChange={(e) => toggle(p, e.target.checked)}
        />
      ),
    },
    {
      key: 'name',
      header: 'Name',
      cell: (p) => (
        <Link href={`/admin/career/employees/${encodeURIComponent(p.id)}`} data-testid="link-career-person" className="font-bold text-royal hover:underline">
          {p.name}
        </Link>
      ),
    },
    { key: 'entity', header: 'Entity', cell: (p) => p.entity || 'None' },
    { key: 'grade', header: 'Grade', cell: (p) => p.grade || 'None' },
    { key: 'family', header: 'Family', cell: (p) => p.family ?? <Chip kind="warn">Not mapped</Chip> },
    { key: 'level', header: 'Level', cell: (p) => p.level ?? 'None' },
    {
      key: 'plan',
      header: 'Plan',
      cell: (p) => (
        <span className="inline-flex flex-wrap items-center gap-1.5">
          {planStatusLabel(p.planStatus)}
          {p.planOverdue ? (
            <Chip kind="bad" data-testid="chip-plan-overdue">
              Overdue
            </Chip>
          ) : null}
        </span>
      ),
    },
  ];

  return (
    <div data-testid="panel-people-body" className="space-y-4">
      <FilterBar
        actions={
          <Can permission="career:manage">
            <Button data-testid="btn-map" disabled={chosen.length === 0} onClick={() => setMapping(true)}>
              {chosen.length > 0 ? `Map ${chosen.length} to ladder` : 'Map to ladder'}
            </Button>
          </Can>
        }
      >
        <SearchInput
          data-testid="search-career-people"
          label="Search people"
          placeholder="Search by name"
          value={search}
          onChange={(v) => {
            setSearch(v);
            reset();
          }}
        />
        <div className="w-56">
          <EntitySelect
            name="entity"
            aria-label="Filter by entity"
            data-testid="filter-entity"
            emptyLabel="All entities"
            value={entity}
            onChange={(v) => {
              setEntity(v);
              reset();
            }}
          />
        </div>
        <Checkbox
          data-testid="filter-unmapped"
          label="Not mapped only"
          checked={unmapped}
          onChange={(e) => {
            setUnmapped(e.target.checked);
            reset();
          }}
        />
        <Checkbox
          data-testid="filter-overdue"
          label="Overdue plan only"
          checked={overdueOnly}
          onChange={(e) => setOverdueOnly(e.target.checked)}
        />
      </FilterBar>
      {chosen.length > 0 ? (
        <p data-testid="selected-count" className="text-[13px] text-muted">
          {chosen.length} selected.{' '}
          <button type="button" className="font-bold text-royal hover:underline" onClick={() => setPicked({})}>
            Clear selection
          </button>
        </p>
      ) : null}
      <QueryBoundary
        query={query}
        isEmpty={(d) => visible(d.data).length === 0}
        empty={{
          title: overdueOnly ? 'No overdue plans on this page' : unmapped ? 'Everyone here is on a ladder' : 'No people found',
          description: overdueOnly || unmapped ? 'Turn off the filter to see everyone.' : 'Try another name or entity.',
          icon: 'people',
        }}
      >
        {(d) => (
          <>
            <DataGrid name="career-people" caption="People and their career ladder" columns={columns} rows={visible(d.data)} rowKey={(r) => r.id} minWidth={760} />
            <Pagination page={page} pageSize={PAGE_SIZE} total={d.page.total ?? d.data.length} onChange={setPage} />
          </>
        )}
      </QueryBoundary>
      <MapDialog
        open={mapping}
        people={chosen}
        onMapped={() => setPicked({})}
        onClose={() => setMapping(false)}
      />
    </div>
  );
}
