'use client';

import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { listOf } from '@/features/ops/http';
import type { Country } from '@/lib/data/countries';
import type { Currency } from '@/lib/data/currencies';

// ---------- lazy static data (kept out of the first-load bundle) ----------

function useLazy<T>(
  load: () => Promise<readonly T[]>,
  cache: { v?: readonly T[]; p?: Promise<readonly T[]> },
) {
  const [data, setData] = useState<readonly T[] | undefined>(cache.v);
  useEffect(() => {
    if (cache.v) {
      setData(cache.v);
      return;
    }
    let live = true;
    cache.p ??= load().then((v) => (cache.v = v));
    void cache.p.then((v) => live && setData(v));
    return () => {
      live = false;
    };
  }, [load, cache]);
  return data;
}

const countryCache: { v?: readonly Country[]; p?: Promise<readonly Country[]> } = {};
const currencyCache: { v?: readonly Currency[]; p?: Promise<readonly Currency[]> } = {};
const loadCountries = () => import('@/lib/data/countries').then((m) => m.COUNTRY_LIST);
const loadCurrencies = () => import('@/lib/data/currencies').then((m) => m.CURRENCY_LIST);

/** ISO 3166 list, loaded on first use. `undefined` while the chunk loads. */
export const useCountries = () => useLazy(loadCountries, countryCache);
/** ISO 4217 list, loaded on first use. `undefined` while the chunk loads. */
export const useCurrencies = () => useLazy(loadCurrencies, currencyCache);

// ---------- tenant reference data ----------

const str = z.string().nullish();
const entitySchema = z
  .object({ id: z.string(), name: z.string(), code: str, currency: str, country: str, status: str })
  .passthrough();
export type EntityOption = {
  id: string;
  name: string;
  code?: string | undefined;
  currency?: string | undefined;
  country?: string | undefined;
};

/** The tenant's entities (legal entities). Own cache key: other hooks cache the same endpoint in other shapes. */
export function useEntityOptions() {
  return useQuery({
    queryKey: ['admin', 'entities', 'options'],
    staleTime: 5 * 60_000,
    queryFn: async () =>
      (await api.get('/admin/entities', { query: { limit: 100 }, schema: listOf(entitySchema) })).data.map(
        (e): EntityOption => ({
          id: e.id,
          name: e.name,
          code: e.code ?? undefined,
          currency: e.currency ?? undefined,
          country: e.country ?? undefined,
        }),
      ),
  });
}

const departmentSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    code: str,
    parent_id: str,
    path: str,
    depth: z.number().nullish(),
    entity_id: str,
    active: z.boolean().nullish(),
  })
  .passthrough();
export interface DepartmentNode {
  id: string;
  name: string;
  code?: string | undefined;
  parentId?: string | undefined;
  /** "Finance / Settlements". Falls back to the name when the API has no hierarchy yet. */
  path: string;
  depth: number;
  /** False for a deactivated department: it stays selectable only where it is already the value. */
  active: boolean;
}

/** Build paths from parent_id when the API sends no `path`; tolerant of a missing parent_id and of cycles. */
export function buildDepartmentTree(rows: z.infer<typeof departmentSchema>[]): DepartmentNode[] {
  const byId = new Map(rows.map((r) => [r.id, r]));
  const pathOf = (r: z.infer<typeof departmentSchema>): { path: string; depth: number } => {
    if (r.path) return { path: r.path, depth: r.depth ?? r.path.split(' / ').length };
    const names: string[] = [];
    const seen = new Set<string>();
    let cur: z.infer<typeof departmentSchema> | undefined = r;
    while (cur && !seen.has(cur.id)) {
      seen.add(cur.id);
      names.unshift(cur.name);
      cur = cur.parent_id ? byId.get(cur.parent_id) : undefined;
    }
    return { path: names.join(' / '), depth: names.length };
  };
  return rows
    .map((r) => ({
      id: r.id,
      name: r.name,
      code: r.code ?? undefined,
      parentId: r.parent_id ?? undefined,
      active: r.active !== false,
      ...pathOf(r),
    }))
    .sort((a, b) => a.path.localeCompare(b.path));
}

const DEPT_PAGE = 100;

/**
 * All departments (active and inactive) in tree order, read page by page (the API caps a page at 100).
 * Key `['admin','departments','options']` sits under the department root key, so every department write refreshes it.
 */
export function useDepartmentNodes() {
  const q = useQuery({
    queryKey: ['admin', 'departments', 'options'],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const rows: z.infer<typeof departmentSchema>[] = [];
      for (let page = 1; page <= 50; page++) {
        const r = await api.get('/admin/departments', {
          query: { limit: DEPT_PAGE, page, sort: 'path' },
          schema: listOf(departmentSchema),
        });
        rows.push(...r.data);
        const total = r.page.total ?? rows.length;
        if (r.data.length < DEPT_PAGE || rows.length >= total) break;
      }
      return rows;
    },
  });
  const data = useMemo(() => (q.data ? buildDepartmentTree(q.data) : undefined), [q.data]);
  return { data, isLoading: q.isLoading, isError: q.isError };
}

const gradeSchema = z
  .object({ id: z.string(), name: z.string(), code: str, level: z.number().nullish() })
  .passthrough();
export interface GradeOption {
  id: string;
  name: string;
  code?: string | undefined;
  level?: number | undefined;
}

export function useGradeOptions() {
  const q = useQuery({
    queryKey: ['admin', 'grades', 'options'],
    staleTime: 5 * 60_000,
    queryFn: async () =>
      (await api.get('/admin/grades', { query: { limit: 100 }, schema: listOf(gradeSchema) })).data,
  });
  const data = useMemo(
    () =>
      q.data
        ?.map((g): GradeOption => ({
          id: g.id,
          name: g.name,
          code: g.code ?? undefined,
          level: g.level ?? undefined,
        }))
        .sort((a, b) => (a.level ?? 0) - (b.level ?? 0) || a.name.localeCompare(b.name)),
    [q.data],
  );
  return { data, isLoading: q.isLoading, isError: q.isError };
}
