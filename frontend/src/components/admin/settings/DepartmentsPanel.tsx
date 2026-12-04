'use client';

import { useEffect, useMemo, useState } from 'react';
import { Button, Chip, EmptyState, ErrorState, SkeletonRows } from '@/components/ui';
import { allIds, ancestorIds, findNode, useDepartmentTree, type DeptNode } from '@/features/departments';
import { useEntityOptions } from '@/features/refs/hooks';
import { errorMessage, isApiError } from '@/lib/errors';
import { CanSettings, SearchBox } from '../people/form';
import {
  DepartmentActiveDialog,
  DepartmentDeleteDialog,
  DepartmentFormDialog,
  DepartmentMoveDialog,
  type EditTarget,
} from './DepartmentDialogs';
import { DepartmentTree } from './DepartmentTree';

/** Organisation structure: the department hierarchy as an accessible, searchable tree with per node actions. */
export function DepartmentsPanel() {
  const [q, setQ] = useState('');
  const [dq, setDq] = useState('');
  const [showInactive, setShowInactive] = useState(true);
  const [expanded, setExpanded] = useState<Set<string> | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [form, setForm] = useState<EditTarget | null>(null);
  // Dialogs hold a snapshot of the node they act on: a background refresh or a new search must not close them.
  const [moving, setMoving] = useState<DeptNode | null>(null);
  const [toggling, setToggling] = useState<DeptNode | null>(null);
  const [deleting, setDeleting] = useState<DeptNode | null>(null);

  useEffect(() => {
    const t = setTimeout(() => setDq(q.trim()), 250);
    return () => clearTimeout(t);
  }, [q]);

  const tree = useDepartmentTree({ q: dq, ...(showInactive ? {} : { active: true }) });
  const entities = useEntityOptions();
  const nodes = useMemo(() => tree.data ?? [], [tree.data]);
  const entityName = (id: string | null | undefined) => (id ? entities.data?.find((e) => e.id === id)?.name : undefined);
  const searching = dq !== '';

  // Default view: roots open so the first sub level shows. A search opens everything the server kept.
  const open = useMemo(() => {
    if (searching) return new Set(allIds(nodes));
    return expanded ?? new Set(nodes.map((n) => n.id));
  }, [searching, expanded, nodes]);

  // A selection that vanished (deleted, filtered out by a search) falls back to nothing.
  const selected = selectedId ? findNode(nodes, selectedId) : undefined;
  useEffect(() => {
    if (selectedId && tree.data && !selected && !searching) setSelectedId(null);
  }, [selectedId, selected, tree.data, searching]);

  const total = useMemo(() => allIds(nodes).length, [nodes]);
  const hasAny = nodes.length > 0;

  return (
    <div data-testid="ref-departments" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="text-base font-extrabold">Departments</h3>
        <CanSettings>
          <Button size="sm" icon="plus" data-testid="btn-new-department" onClick={() => setForm({ mode: 'create', parentId: '' })}>
            Add top level department
          </Button>
        </CanSettings>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <SearchBox name="departments" value={q} onChange={setQ} placeholder="Search name, code or path" />
        <label className="flex items-center gap-2 text-[13px] font-semibold">
          <input
            type="checkbox"
            data-testid="toggle-show-inactive"
            checked={showInactive}
            onChange={(e) => setShowInactive(e.target.checked)}
          />
          Show inactive
        </label>
        {hasAny && !searching ? (
          <span className="flex gap-1">
            <Button size="sm" variant="ghost" data-testid="btn-expand-all" onClick={() => setExpanded(new Set(allIds(nodes)))}>
              Expand all
            </Button>
            <Button size="sm" variant="ghost" data-testid="btn-collapse-all" onClick={() => setExpanded(new Set())}>
              Collapse all
            </Button>
          </span>
        ) : null}
      </div>

      <div data-testid="list-departments" aria-busy={tree.isFetching}>
        {tree.isLoading ? (
          <SkeletonRows rows={5} />
        ) : tree.isError ? (
          <ErrorState
            message={errorMessage(tree.error)}
            {...(isApiError(tree.error) && tree.error.requestId ? { requestId: tree.error.requestId } : {})}
            onRetry={() => void tree.refetch()}
          />
        ) : !hasAny ? (
          searching ? (
            <EmptyState icon="search" title="No department matches" description="Try a different name, code or path." />
          ) : (
            <EmptyState
              icon="grid"
              title="No departments yet"
              description="Departments group people and roll up into reports. Start with the top level ones."
              action={
                <CanSettings>
                  <Button icon="plus" data-testid="btn-empty-add-department" onClick={() => setForm({ mode: 'create', parentId: '' })}>
                    Add the first department
                  </Button>
                </CanSettings>
              }
            />
          )
        ) : (
          <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
            <div className="min-w-0 rounded-card border border-line bg-white p-2">
              <DepartmentTree
                nodes={nodes}
                expanded={open}
                onExpandedChange={setExpanded}
                selectedId={selectedId}
                onSelect={setSelectedId}
                entityName={entityName}
                searching={searching}
              />
              <p className="px-2 pt-2 text-xs text-muted">
                {total} department{total === 1 ? '' : 's'}
                {searching ? ' shown (matches and the departments above them)' : ''}. Use the arrow keys to move through the tree.
              </p>
            </div>
            <aside
              data-testid="department-details"
              aria-label="Selected department"
              className="h-fit rounded-card border border-line bg-white p-4 lg:sticky lg:top-4"
            >
              {selected ? (
                <div className="flex flex-col gap-3">
                  <div>
                    <p className="text-xs font-bold uppercase tracking-wide text-muted">Selected</p>
                    <p data-testid="department-path" className="text-sm font-extrabold">
                      {selected.path}
                    </p>
                    <p className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted">
                      {selected.code}
                      {entityName(selected.entity_id) ? <span>{entityName(selected.entity_id)}</span> : <span>Group wide</span>}
                      <Chip kind={selected.active ? 'good' : 'neutral'}>{selected.active ? 'Active' : 'Inactive'}</Chip>
                    </p>
                    <p className="mt-1 text-xs text-muted">
                      {selected.employee_count} direct, {selected.employee_count_total} including sub departments
                    </p>
                  </div>
                  <CanSettings>
                    <div className="flex flex-wrap gap-2" role="group" aria-label={`Actions for ${selected.name}`}>
                      <Button
                        size="sm"
                        icon="plus"
                        data-testid="btn-add-subdepartment"
                        disabled={!selected.active || selected.depth >= 8}
                        title={selected.depth >= 8 ? 'This is the deepest level allowed' : !selected.active ? 'Activate it first' : undefined}
                        onClick={() => setForm({ mode: 'create', parentId: selected.id })}
                      >
                        Add sub department
                      </Button>
                      <Button size="sm" variant="outline" icon="edit" data-testid="btn-edit-department" onClick={() => setForm({ mode: 'edit', node: selected })}>
                        Edit
                      </Button>
                      <Button size="sm" variant="outline" data-testid="btn-move-department" onClick={() => setMoving(selected)}>
                        Move
                      </Button>
                      <Button size="sm" variant="outline" data-testid="btn-deactivate-department" onClick={() => setToggling(selected)}>
                        {selected.active ? 'Deactivate' : 'Activate'}
                      </Button>
                      <Button size="sm" variant="danger" icon="trash" data-testid="btn-delete-department" onClick={() => setDeleting(selected)}>
                        Delete
                      </Button>
                    </div>
                  </CanSettings>
                </div>
              ) : (
                <p className="text-sm text-muted">Select a department to add a sub department, edit, move, deactivate or delete it.</p>
              )}
            </aside>
          </div>
        )}
      </div>

      <DepartmentFormDialog
        target={form}
        onClose={() => setForm(null)}
        onSaved={(id) => {
          setSelectedId(id);
          if (form?.mode === 'create') {
            // A new department must be visible: drop a search that would hide it and open everything above it.
            setQ('');
            setDq('');
            if (form.parentId) {
              const base = expanded ?? new Set(nodes.map((n) => n.id));
              setExpanded(new Set([...base, ...ancestorIds(nodes, form.parentId), form.parentId]));
            }
          }
        }}
      />
      <DepartmentMoveDialog node={moving} onClose={() => setMoving(null)} />
      <DepartmentActiveDialog node={toggling} onClose={() => setToggling(null)} />
      <DepartmentDeleteDialog
        node={deleting}
        onClose={() => setDeleting(null)}
        onDeactivate={(n) => {
          setDeleting(null);
          setToggling(n);
        }}
      />
    </div>
  );
}
