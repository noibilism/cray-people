'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useMemo, useState } from 'react';
import {
  Avatar,
  Button,
  EmptyState,
  ErrorState,
  FilterChip,
  PageHeader,
  SkeletonRows,
  StateTabs,
  Table,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  useToast,
} from '@/components/ui';
import { deptLabel } from '@/features/common';
import { useEntities } from '@/features/dashboard/hooks';
import { useExportPeople, usePeople, type PeopleFilters } from '@/features/people/hooks';
import { PEOPLE_STATUSES, personName } from '@/features/people/schemas';
import { Can } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { FilterPicker, FilterSelect, SearchBox } from './form';
import { ChangeRequestsPanel } from './ChangeRequestsPanel';
import { ImportDialog } from './ImportDialog';
import { PersonDialog } from './PersonDialog';
import { EmployeeStatus } from './status';

interface SavedFilter {
  name: string;
  entity: string;
  status: string;
  country: string;
}
const SAVED_KEY = 'cray.people.savedFilters.v1';

/** Saved filters hold only entity, status and country: no search text or personal data in browser storage. */
function loadSaved(): SavedFilter[] {
  try {
    const raw = localStorage.getItem(SAVED_KEY);
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? (parsed as SavedFilter[]).filter((s) => typeof s?.name === 'string') : [];
  } catch {
    return [];
  }
}

export function PeopleView() {
  const router = useRouter();
  const toast = useToast();
  const [q, setQ] = useState('');
  const [dq, setDq] = useState('');
  const [entity, setEntity] = useState('');
  const [status, setStatus] = useState('');
  const [country, setCountry] = useState('');
  const [department, setDepartment] = useState('');
  const [includeSub, setIncludeSub] = useState(true);
  const [cursors, setCursors] = useState<string[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [adding, setAdding] = useState(false);
  const [importing, setImporting] = useState(false);
  const [saved, setSaved] = useState<SavedFilter[]>([]);
  const [tab, setTab] = useState('people');

  useEffect(() => setSaved(loadSaved()), []);
  useEffect(() => {
    const t = setTimeout(() => setDq(q), 300);
    return () => clearTimeout(t);
  }, [q]);
  const cursor = cursors[cursors.length - 1];
  const filters: PeopleFilters = { q: dq, entity, status, country, department, includeDescendants: includeSub, cursor };
  const resetPaging = () => {
    setCursors([]);
    setSelected(new Set());
  };

  const entities = useEntities();
  const list = usePeople(filters);
  const exportMut = useExportPeople();
  const rows = useMemo(() => list.data?.data ?? [], [list.data]);
  const total = list.data?.page.total ?? rows.length;
  const next = list.data?.page.next_cursor ?? undefined;
  const entityOptions = (entities.data ?? []).map((e) => ({ value: e.id, label: e.name }));
  const anyFilter = Boolean(dq || entity || status || country || department);

  const persistSaved = (s: SavedFilter[]) => {
    setSaved(s);
    try {
      localStorage.setItem(SAVED_KEY, JSON.stringify(s));
    } catch {
      /* storage may be unavailable; saved filters are a convenience only */
    }
  };
  const saveCurrent = () => {
    const name = window.prompt('Name this filter')?.trim();
    if (!name) return;
    persistSaved([...saved.filter((s) => s.name !== name), { name, entity, status, country }]);
    toast.success('Filter saved', name);
  };
  const apply = (s: SavedFilter) => {
    setEntity(s.entity);
    setStatus(s.status);
    setCountry(s.country);
    resetPaging();
  };

  const allOnPage = rows.length > 0 && rows.every((r) => selected.has(r.id));
  const toggle = (id: string) =>
    setSelected((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const doExport = (ids?: string[]) =>
    exportMut.mutate(
      { filters, ...(ids ? { ids } : {}) },
      {
        onSuccess: () => toast.success('Export ready', 'The CSV download has started.'),
        onError: (e) => toast.error('Could not export', errorMessage(e)),
      },
    );
  const copyEmails = async () => {
    const emails = rows.filter((r) => selected.has(r.id) && r.email).map((r) => r.email);
    try {
      await navigator.clipboard.writeText(emails.join(', '));
      toast.success('Copied', `${emails.length} email addresses`);
    } catch {
      toast.error('Could not copy', 'Clipboard access was denied.');
    }
  };

  return (
    <div data-testid="page-admin-people" className="flex flex-col gap-5">
      <PageHeader
        title="People"
        description={
          list.data
            ? `${total} employee record${total === 1 ? '' : 's'}${entityOptions.length ? ` across ${entityOptions.length} entities` : ''}`
            : 'Employee records'
        }
        actions={
          <>
            <Button
              variant="outline"
              icon="dl"
              data-testid="btn-export"
              loading={exportMut.isPending}
              onClick={() => doExport()}
            >
              Export
            </Button>
            <Can permission="people:write">
              <Button
                variant="outline"
                icon="upload"
                data-testid="btn-import"
                onClick={() => setImporting(true)}
              >
                Import CSV
              </Button>
              <Button icon="plus" data-testid="btn-add-person" onClick={() => setAdding(true)}>
                Add employee
              </Button>
            </Can>
          </>
        }
      />

      <StateTabs
        label="People sections"
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'people', label: 'People' },
          { id: 'change-requests', label: 'Change requests' },
        ]}
      />
      {tab === 'change-requests' ? (
        <ChangeRequestsPanel />
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <SearchBox
              name="people"
              value={q}
              onChange={(v) => {
                setQ(v);
                resetPaging();
              }}
              placeholder="Search name, email or ID"
            />
            <FilterPicker
              kind="entity"
              name="entity"
              label="Entity"
              value={entity}
              onChange={(v) => {
                setEntity(v);
                resetPaging();
              }}
              allLabel="All entities"
            />
            <FilterSelect
              name="status"
              label="Status"
              value={status}
              onChange={(v) => {
                setStatus(v);
                resetPaging();
              }}
              options={PEOPLE_STATUSES}
              allLabel="All statuses"
            />
            <FilterPicker
              kind="department"
              name="department"
              label="Department"
              value={department}
              onChange={(v) => {
                setDepartment(v);
                resetPaging();
              }}
              allLabel="All departments"
            />
            {department ? (
              <label className="flex h-10 items-center gap-2 text-[13px] font-semibold">
                <input
                  type="checkbox"
                  data-testid="toggle-include-sub"
                  checked={includeSub}
                  onChange={(e) => {
                    setIncludeSub(e.target.checked);
                    resetPaging();
                  }}
                />
                Include sub departments
              </label>
            ) : null}
            <FilterPicker
              kind="country"
              name="country"
              label="Country"
              value={country}
              onChange={(v) => {
                setCountry(v);
                resetPaging();
              }}
              allLabel="All countries"
            />
          </div>
          <div className="flex flex-wrap items-center gap-2" aria-label="Saved filters" role="group">
            {saved.map((s) => (
              <span key={s.name} className="inline-flex items-center">
                <FilterChip
                  active={s.entity === entity && s.status === status && s.country === country}
                  onClick={() => apply(s)}
                >
                  {s.name}
                </FilterChip>
                <button
                  type="button"
                  aria-label={`Remove saved filter ${s.name}`}
                  className="-ml-1 h-9 rounded-r-full px-2 text-xs font-bold text-muted hover:text-bad"
                  onClick={() => persistSaved(saved.filter((x) => x.name !== s.name))}
                >
                  ×
                </button>
              </span>
            ))}
            {entity || status || country ? (
              <Button variant="ghost" size="sm" data-testid="btn-save-filter" onClick={saveCurrent}>
                Save this filter
              </Button>
            ) : null}
            {anyFilter ? (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  setQ('');
                  setEntity('');
                  setStatus('');
                  setCountry('');
                  setDepartment('');
                  setIncludeSub(true);
                  resetPaging();
                }}
              >
                Clear filters
              </Button>
            ) : null}
          </div>

          {selected.size > 0 ? (
            <div
              role="region"
              aria-label="Bulk actions"
              data-testid="bulk-bar"
              className="flex flex-wrap items-center gap-3 rounded-xl bg-tint px-4 py-2.5 text-sm font-bold"
            >
              <span>{selected.size} selected</span>
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-export-selected"
                onClick={() => doExport([...selected])}
              >
                Export selected
              </Button>
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-copy-emails"
                onClick={() => void copyEmails()}
              >
                Copy emails
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())}>
                Clear selection
              </Button>
            </div>
          ) : null}

          <div data-testid="list-people">
            {list.isLoading ? (
              <SkeletonRows rows={8} />
            ) : list.isError ? (
              <ErrorState
                message={errorMessage(list.error)}
                {...(isApiError(list.error) && list.error.requestId
                  ? { requestId: list.error.requestId }
                  : {})}
                onRetry={() => void list.refetch()}
              />
            ) : rows.length === 0 ? (
              <EmptyState
                icon="people"
                title={anyFilter ? 'No one matches these filters' : 'No employees yet'}
                description={
                  anyFilter
                    ? 'Try a different search or clear the filters.'
                    : 'Add an employee or import a CSV to get started.'
                }
              />
            ) : (
              <Table caption="Employees" minWidth={980}>
                <THead>
                  <Tr>
                    <Th className="w-10">
                      <input
                        type="checkbox"
                        aria-label="Select all on this page"
                        checked={allOnPage}
                        onChange={() => setSelected(allOnPage ? new Set() : new Set(rows.map((r) => r.id)))}
                      />
                    </Th>
                    <Th>Employee</Th>
                    <Th>Job title</Th>
                    <Th>Department</Th>
                    <Th>Entity</Th>
                    <Th>Location</Th>
                    <Th>Status</Th>
                    <Th>Start date</Th>
                  </Tr>
                </THead>
                <TBody>
                  {rows.map((p) => {
                    const name = personName(p);
                    return (
                      <Tr
                        key={p.id}
                        interactive
                        data-testid="row-people"
                        onClick={() => router.push(`/admin/people/${p.id}`)}
                      >
                        <Td onClick={(e) => e.stopPropagation()}>
                          <input
                            type="checkbox"
                            aria-label={`Select ${name}`}
                            checked={selected.has(p.id)}
                            onChange={() => toggle(p.id)}
                          />
                        </Td>
                        <Td>
                          <span className="flex items-center gap-3">
                            <Avatar name={name} src={p.avatar_url ?? null} size={34} />
                            <span>
                              <Link
                                href={`/admin/people/${p.id}`}
                                onClick={(e) => e.stopPropagation()}
                                className="font-bold hover:underline"
                              >
                                {name}
                              </Link>
                              <span className="block text-xs text-muted">{p.employee_no ?? p.email}</span>
                            </span>
                          </span>
                        </Td>
                        <Td>{p.job_title ?? '-'}</Td>
                        <Td>{deptLabel(p) || '-'}</Td>
                        <Td>{p.entity_name ?? '-'}</Td>
                        <Td>{p.location ?? '-'}</Td>
                        <Td>
                          <EmployeeStatus
                            status={p.status}
                            lastDay={p.last_day ? formatDate(p.last_day) : null}
                          />
                        </Td>
                        <Td>{p.start_date ? formatDate(p.start_date) : '-'}</Td>
                      </Tr>
                    );
                  })}
                </TBody>
              </Table>
            )}
          </div>

          {rows.length > 0 ? (
            <nav aria-label="Pagination" className="flex items-center justify-between text-[13px] text-muted">
              <span>
                Showing {rows.length} of {total}
              </span>
              <span className="flex gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={cursors.length === 0}
                  onClick={() => setCursors((c) => c.slice(0, -1))}
                >
                  Previous
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!next}
                  onClick={() => next && setCursors((c) => [...c, next])}
                >
                  Next
                </Button>
              </span>
            </nav>
          ) : null}
        </>
      )}

      <PersonDialog open={adding} onClose={() => setAdding(false)} />
      <ImportDialog open={importing} onClose={() => setImporting(false)} />
    </div>
  );
}
