'use client';

import { useState } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { Skeleton } from '@/components/ui/Skeleton';
import { cn } from '@/lib/cn';
import { errorMessage } from '@/lib/errors';
import { useOrgChart } from '@/features/directory/hooks';
import type { OrgNode } from '@/features/directory/schemas';

function Node({
  node,
  depth,
  maxOpenDepth,
  highlightId,
  onSelect,
}: {
  node: OrgNode;
  depth: number;
  maxOpenDepth: number;
  highlightId?: string;
  onSelect?: (id: string) => void;
}) {
  const hasKids = node.reports.length > 0;
  const [open, setOpen] = useState(depth < maxOpenDepth);
  return (
    <li
      role="treeitem"
      aria-expanded={hasKids ? open : undefined}
      aria-selected={node.id === highlightId}
      className="relative"
    >
      <div
        className={cn(
          'flex items-center gap-2.5 rounded-xl border px-3 py-2',
          node.id === highlightId ? 'border-royal bg-tint' : 'border-line bg-white',
        )}
      >
        {hasKids ? (
          <button
            type="button"
            onClick={() => setOpen((o) => !o)}
            aria-label={`${open ? 'Collapse' : 'Expand'} ${node.name}'s team`}
            className="flex h-8 w-8 flex-none items-center justify-center rounded-lg text-muted hover:bg-soft"
          >
            <Icon name={open ? 'chevronDown' : 'chevronRight'} size={16} />
          </button>
        ) : (
          <span className="w-8 flex-none" aria-hidden="true" />
        )}
        <button
          type="button"
          onClick={() => onSelect?.(node.id)}
          disabled={!onSelect}
          className="flex min-w-0 flex-1 items-center gap-2.5 text-left disabled:cursor-default"
        >
          <Avatar name={node.name} src={node.avatar_url} size={32} />
          <span className="min-w-0">
            <span className="block truncate text-sm font-bold">{node.name}</span>
            {node.title ? <span className="block truncate text-xs text-muted">{node.title}</span> : null}
          </span>
        </button>
        {hasKids ? (
          <span className="flex-none text-xs font-semibold text-muted">{node.reports.length} direct</span>
        ) : null}
      </div>
      {hasKids && open ? (
        <ul role="group" className="ml-5 mt-2 space-y-2 border-l-2 border-line pl-4">
          {node.reports.map((c) => (
            <Node
              key={c.id}
              node={c}
              depth={depth + 1}
              maxOpenDepth={maxOpenDepth}
              highlightId={highlightId}
              onSelect={onSelect}
            />
          ))}
        </ul>
      ) : null}
    </li>
  );
}

export function OrgTree({
  roots,
  highlightId,
  onSelect,
  maxOpenDepth = 2,
}: {
  roots: OrgNode[];
  highlightId?: string;
  onSelect?: (id: string) => void;
  maxOpenDepth?: number;
}) {
  return (
    <ul role="tree" aria-label="Organisation chart" className="space-y-2">
      {roots.map((r) => (
        <Node
          key={r.id}
          node={r}
          depth={0}
          maxOpenDepth={maxOpenDepth}
          highlightId={highlightId}
          onSelect={onSelect}
        />
      ))}
    </ul>
  );
}

/** Fetches `/org-chart?root=` and renders the tree with its loading, error and empty states. */
export function OrgChart({
  root,
  highlightId,
  onSelect,
  testId = 'org-chart',
  maxOpenDepth,
}: {
  root?: string | null;
  highlightId?: string;
  onSelect?: (id: string) => void;
  testId?: string;
  maxOpenDepth?: number;
}) {
  const q = useOrgChart(root);
  return (
    <div data-testid={testId}>
      {q.isLoading ? (
        <div role="status" aria-label="Loading org chart" className="space-y-2">
          <Skeleton className="h-14" />
          <Skeleton className="ml-9 h-14" />
          <Skeleton className="ml-9 h-14" />
        </div>
      ) : q.isError ? (
        <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
      ) : !q.data || q.data.length === 0 ? (
        <EmptyState icon="people" title="No reporting lines yet" className="py-8" />
      ) : (
        <OrgTree roots={q.data} highlightId={highlightId} onSelect={onSelect} maxOpenDepth={maxOpenDepth} />
      )}
    </div>
  );
}
