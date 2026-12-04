'use client';

import { useEffect, useMemo, useRef, type KeyboardEvent } from 'react';
import { Chip, Icon } from '@/components/ui';
import { visibleRows, type DeptNode } from '@/features/departments';
import { cn } from '@/lib/cn';

interface Props {
  nodes: readonly DeptNode[];
  expanded: ReadonlySet<string>;
  onExpandedChange: (next: Set<string>) => void;
  selectedId: string | null;
  onSelect: (id: string) => void;
  entityName: (id: string | null | undefined) => string | undefined;
  /** Search is active: matches are highlighted, ancestors that only lead to a match are dimmed. */
  searching: boolean;
  label?: string;
}

/**
 * Accessible tree (WAI-ARIA tree pattern): one tab stop, Up/Down move, Right expands or enters the first child,
 * Left collapses or goes to the parent, Home/End jump, `*` expands the siblings, Enter/Space select.
 * A group is attached to its parent with `aria-owns` so the row can stay a plain block with its own focus ring.
 */
export function DepartmentTree({
  nodes,
  expanded,
  onExpandedChange,
  selectedId,
  onSelect,
  entityName,
  searching,
  label = 'Departments',
}: Props) {
  const rows = useMemo(() => visibleRows(nodes, expanded), [nodes, expanded]);
  const rowRefs = useRef(new Map<string, HTMLElement>());
  // The row that holds the tab stop: the selection when it is visible, otherwise the first row.
  const tabStop = rows.some((r) => r.node.id === selectedId) ? selectedId : rows[0]?.node.id;
  const pendingFocus = useRef<string | null>(null);

  useEffect(() => {
    if (pendingFocus.current) {
      rowRefs.current.get(pendingFocus.current)?.focus();
      pendingFocus.current = null;
    }
  });

  const focusRow = (id: string | undefined) => {
    if (!id) return;
    pendingFocus.current = id;
    rowRefs.current.get(id)?.focus();
  };
  const toggle = (id: string, open: boolean) => {
    const next = new Set(expanded);
    if (open) next.add(id);
    else next.delete(id);
    onExpandedChange(next);
  };

  const onKeyDown = (e: KeyboardEvent, i: number) => {
    const row = rows[i];
    if (!row) return;
    const { node } = row;
    const hasKids = Boolean(node.children?.length);
    switch (e.key) {
      case 'ArrowDown':
        focusRow(rows[i + 1]?.node.id);
        break;
      case 'ArrowUp':
        focusRow(rows[i - 1]?.node.id);
        break;
      case 'Home':
        focusRow(rows[0]?.node.id);
        break;
      case 'End':
        focusRow(rows[rows.length - 1]?.node.id);
        break;
      case 'ArrowRight':
        if (hasKids && !expanded.has(node.id)) toggle(node.id, true);
        else if (hasKids) focusRow(rows[i + 1]?.node.id);
        break;
      case 'ArrowLeft':
        if (hasKids && expanded.has(node.id)) toggle(node.id, false);
        else if (row.parent) focusRow(row.parent);
        break;
      case '*': {
        const next = new Set(expanded);
        for (const r of rows) if (r.parent === row.parent && r.node.children?.length) next.add(r.node.id);
        onExpandedChange(next);
        break;
      }
      case 'Enter':
      case ' ':
        onSelect(node.id);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  const renderLevel = (list: readonly DeptNode[], level: number) => (
    <>
      {list.map((node, idx) => {
        const i = rows.findIndex((r) => r.node.id === node.id);
        const hasKids = Boolean(node.children?.length);
        const open = hasKids && expanded.has(node.id);
        const selected = node.id === selectedId;
        const entity = entityName(node.entity_id);
        const groupId = `dept-group-${node.id}`;
        const dim = searching && node.match === false;
        return (
          <li key={node.id} role="none">
            <div
              role="treeitem"
              ref={(el) => {
                if (el) rowRefs.current.set(node.id, el);
                else rowRefs.current.delete(node.id);
              }}
              data-testid="row-departments"
              data-id={node.id}
              data-level={level}
              data-active={node.active ? 'true' : 'false'}
              aria-level={level}
              aria-posinset={idx + 1}
              aria-setsize={list.length}
              aria-selected={selected}
              aria-expanded={hasKids ? open : undefined}
              aria-owns={open ? groupId : undefined}
              tabIndex={node.id === tabStop ? 0 : -1}
              onClick={() => onSelect(node.id)}
              onKeyDown={(e) => i >= 0 && onKeyDown(e, i)}
              style={{ paddingLeft: `${Math.min(level - 1, 7) * 18 + 8}px` }}
              className={cn(
                'flex min-h-11 cursor-pointer flex-wrap items-center gap-x-3 gap-y-1 rounded-ctl border py-1.5 pr-3 text-sm outline-none',
                'focus-visible:outline focus-visible:outline-[3px] focus-visible:outline-offset-1 focus-visible:outline-royal',
                selected ? 'border-royal bg-tint' : 'border-transparent hover:bg-soft',
              )}
            >
              <span
                aria-hidden="true"
                data-testid="tree-toggle"
                onClick={(e) => {
                  e.stopPropagation();
                  if (hasKids) toggle(node.id, !open);
                }}
                className={cn(
                  'flex h-7 w-7 shrink-0 items-center justify-center rounded-ctl text-muted',
                  hasKids ? 'hover:bg-white' : 'opacity-0',
                )}
              >
                <Icon name="chevronRight" size={14} className={cn('transition-transform', open && 'rotate-90')} />
              </span>
              <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5">
                <span
                  className={cn(
                    'font-bold',
                    node.match === true && searching && 'rounded bg-yellow/40 px-1',
                    (dim || !node.active) && 'text-muted',
                  )}
                >
                  {node.name}
                </span>
                {node.code ? <span className="text-xs font-semibold text-muted">{node.code}</span> : null}
                {entity ? <span className="text-xs text-muted">{entity}</span> : null}
                {!node.active ? <Chip kind="neutral">Inactive</Chip> : null}
              </span>
              <span className="ml-auto shrink-0 text-xs text-muted">
                <span aria-hidden="true" data-testid="headcount">
                  <span className="font-bold text-navy">{node.employee_count}</span> direct
                  {hasKids || node.employee_count_total !== node.employee_count ? (
                    <>
                      {' · '}
                      <span className="font-bold text-navy">{node.employee_count_total}</span> total
                    </>
                  ) : null}
                </span>
                <span className="sr-only">
                  {node.employee_count} people directly in this department
                  {hasKids ? `, ${node.employee_count_total} including sub departments` : ''}
                </span>
              </span>
            </div>
            {open ? (
              <ul role="group" id={groupId}>
                {renderLevel(node.children ?? [], level + 1)}
              </ul>
            ) : null}
          </li>
        );
      })}
    </>
  );

  return (
    <ul role="tree" aria-label={label} data-testid="departments-tree" className="flex flex-col gap-0.5">
      {renderLevel(nodes, 1)}
    </ul>
  );
}
