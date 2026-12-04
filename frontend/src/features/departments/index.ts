'use client';

import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { idem, str } from '../common';

/** Mirrors `MaxDepartmentDepth` on the server: a root is depth 1. */
export const MAX_DEPARTMENT_DEPTH = 8;

const baseShape = {
  id: z.string(),
  code: z.string().default(''),
  name: z.string(),
  entity_id: str,
  parent_id: str,
  active: z.boolean().default(true),
  path: z.string().default(''),
  depth: z.number().default(1),
  child_count: z.number().default(0),
  employee_count: z.number().default(0),
  employee_count_total: z.number().default(0),
  match: z.boolean().nullish(),
};

export interface DeptNode {
  id: string;
  code: string;
  name: string;
  entity_id?: string | null | undefined;
  parent_id?: string | null | undefined;
  active: boolean;
  path: string;
  depth: number;
  child_count: number;
  employee_count: number;
  employee_count_total: number;
  match?: boolean | null | undefined;
  children?: DeptNode[] | null | undefined;
}

export const deptNodeSchema: z.ZodType<DeptNode> = z.object({
  ...baseShape,
  get children() {
    return z.array(deptNodeSchema).nullish();
  },
}) as unknown as z.ZodType<DeptNode>;

/** Query-key root of every department query. Changing it invalidates the tree, the flat lists and the shared selects. */
export const DEPARTMENT_KEY = ['admin', 'departments'] as const;

export interface TreeFilters {
  q?: string;
  active?: boolean;
  entity_id?: string;
}

export function useDepartmentTree(f: TreeFilters = {}) {
  return useQuery({
    queryKey: [...DEPARTMENT_KEY, 'tree', f],
    // Typing in the search box changes the key; keep the old tree on screen until the new one arrives.
    placeholderData: keepPreviousData,
    queryFn: async () =>
      (
        await api.get('/admin/departments/tree', {
          query: { q: f.q || undefined, active: f.active, entity_id: f.entity_id || undefined },
          schema: z.object({ data: z.array(deptNodeSchema) }),
        })
      ).data,
  });
}

/**
 * Every department query shows paths, counts or options that a write can change (a move rewrites the path of the
 * whole subtree, which people, vacancies, claims and the directory display). Mark all of them stale; the ones on screen refetch.
 */
export function invalidateDepartments(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: DEPARTMENT_KEY });
  void qc.invalidateQueries({ queryKey: ['admin'] });
  void qc.invalidateQueries({ queryKey: ['directory'] });
  void qc.invalidateQueries({ queryKey: ['lookup'] });
  void qc.invalidateQueries({ queryKey: ['me'] });
}

export interface DeptWrite {
  code?: string;
  name?: string;
  entity_id?: string | null;
  parent_id?: string | null;
  active?: boolean;
}

export function useCreateDepartment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: DeptWrite) =>
      api.post('/admin/departments', body, { idempotencyKey: idem(), schema: oneOf(deptNodeSchema) }),
    onSuccess: () => invalidateDepartments(qc),
  });
}

export function useUpdateDepartment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: DeptWrite }) =>
      api.patch(`/admin/departments/${encodeURIComponent(id)}`, body, {
        idempotencyKey: idem(),
        schema: oneOf(deptNodeSchema),
      }),
    onSuccess: () => invalidateDepartments(qc),
  });
}

export function useDeleteDepartment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, reassignTo }: { id: string; reassignTo?: string | undefined }) =>
      api.delete(`/admin/departments/${encodeURIComponent(id)}`, {
        query: { reassign_to: reassignTo || undefined },
        idempotencyKey: idem(),
      }),
    onSuccess: () => invalidateDepartments(qc),
  });
}

// ---------- pure helpers ----------

/** Flattened tree in display order with the visible rows given the expanded set. */
export function visibleRows(
  nodes: readonly DeptNode[],
  expanded: ReadonlySet<string>,
  level = 1,
  parent: string | null = null,
): { node: DeptNode; level: number; parent: string | null; posInSet: number; setSize: number }[] {
  const out: { node: DeptNode; level: number; parent: string | null; posInSet: number; setSize: number }[] = [];
  nodes.forEach((node, i) => {
    out.push({ node, level, parent, posInSet: i + 1, setSize: nodes.length });
    if (node.children?.length && expanded.has(node.id)) {
      out.push(...visibleRows(node.children, expanded, level + 1, node.id));
    }
  });
  return out;
}

/** Ids of the departments above `id` (nearest last), or [] when it is not in the tree. */
export function ancestorIds(nodes: readonly DeptNode[], id: string): string[] {
  const walk = (list: readonly DeptNode[], trail: string[]): string[] | null => {
    for (const n of list) {
      if (n.id === id) return trail;
      const hit = n.children?.length ? walk(n.children, [...trail, n.id]) : null;
      if (hit) return hit;
    }
    return null;
  };
  return walk(nodes, []) ?? [];
}

export function allIds(nodes: readonly DeptNode[], out: string[] = []): string[] {
  for (const n of nodes) {
    out.push(n.id);
    if (n.children?.length) allIds(n.children, out);
  }
  return out;
}

export function findNode(nodes: readonly DeptNode[], id: string): DeptNode | undefined {
  for (const n of nodes) {
    if (n.id === id) return n;
    const hit = n.children?.length ? findNode(n.children, id) : undefined;
    if (hit) return hit;
  }
  return undefined;
}

interface Linked {
  id: string;
  parentId?: string | undefined;
}

/** The department and every department below it, from parent links. Tolerant of cycles. */
export function subtreeIds(all: readonly Linked[], id: string): Set<string> {
  const kids = new Map<string, string[]>();
  for (const d of all) if (d.parentId) kids.set(d.parentId, [...(kids.get(d.parentId) ?? []), d.id]);
  const out = new Set<string>([id]);
  const stack = [id];
  while (stack.length) {
    for (const c of kids.get(stack.pop()!) ?? []) {
      if (!out.has(c)) {
        out.add(c);
        stack.push(c);
      }
    }
  }
  return out;
}

/** Levels in the subtree rooted at `id` (a leaf is 1). */
export function subtreeHeight(all: readonly (Linked & { depth: number })[], id: string): number {
  const ids = subtreeIds(all, id);
  const base = all.find((d) => d.id === id)?.depth ?? 1;
  let max = base;
  for (const d of all) if (ids.has(d.id)) max = Math.max(max, d.depth);
  return max - base + 1;
}

/**
 * Departments a node may NOT be moved under: itself, its descendants, inactive departments and anything that
 * would push the moved subtree past the maximum depth. Matches the server's 422 reasons.
 */
export function invalidParentIds(
  all: readonly (Linked & { depth: number; active?: boolean | undefined })[],
  id: string,
): Set<string> {
  const bad = subtreeIds(all, id);
  const height = subtreeHeight(all, id);
  for (const d of all) {
    if (d.active === false || d.depth + height > MAX_DEPARTMENT_DEPTH) bad.add(d.id);
  }
  return bad;
}

/** What the server reports on a 409 delete. */
export interface DeleteBlocker {
  reason: 'has_children' | 'has_employees' | 'has_children_and_employees' | 'in_use' | string;
  children: number;
  employees: number;
  usage: Record<string, number>;
  reassignParam?: string | undefined;
  deactivate: boolean;
}

export function parseDeleteBlocker(details: Record<string, unknown>): DeleteBlocker {
  const n = (v: unknown) => (typeof v === 'number' ? v : 0);
  const usage: Record<string, number> = {};
  if (details.usage && typeof details.usage === 'object') {
    for (const [k, v] of Object.entries(details.usage as Record<string, unknown>)) if (typeof v === 'number') usage[k] = v;
  }
  return {
    reason: typeof details.reason === 'string' ? details.reason : 'has_children',
    children: n(details.children),
    employees: n(details.employees),
    usage,
    reassignParam: typeof details.reassign_param === 'string' ? details.reassign_param : undefined,
    deactivate: details.deactivate === true,
  };
}

