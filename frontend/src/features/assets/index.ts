'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, post, type Query } from '@/features/ops/http';

const personish = z
  .union([z.string(), z.object({ id: z.string().nullish(), name: z.string().nullish() })])
  .nullish();

export const assetSchema = z.object({
  id: z.string(),
  asset_tag: z.string(),
  model: z.string().nullish(),
  type: z.string().nullish(),
  serial: z.string().nullish(),
  condition: z.string().nullish(),
  status: z.string().default('in_stock'),
  location: z.string().nullish(),
  assigned_to: personish,
  assignee_name: z.string().nullish(),
  department: z.string().nullish(),
  department_path: z.string().nullish(),
  note: z.string().nullish(),
});
export type Asset = z.infer<typeof assetSchema>;

export function assigneeOf(a: Asset): string {
  if (a.assignee_name) return a.assignee_name;
  if (typeof a.assigned_to === 'string') return a.assigned_to;
  return a.assigned_to?.name ?? '';
}

export const assetStatusMap = {
  assigned: { label: 'Assigned', kind: 'info' },
  in_use: { label: 'Assigned', kind: 'info' },
  in_stock: { label: 'In stock', kind: 'good' },
  available: { label: 'In stock', kind: 'good' },
  in_repair: { label: 'In repair', kind: 'warn' },
  repair: { label: 'In repair', kind: 'warn' },
  ack_pending: { label: 'Acknowledgement pending', kind: 'warn' },
  retired: { label: 'Retired', kind: 'neutral' },
  lost: { label: 'Lost', kind: 'bad' },
} as const;

export const ASSET_TYPES = [
  { value: 'laptop', label: 'Laptop' },
  { value: 'phone', label: 'Phone' },
  { value: 'tablet', label: 'Tablet' },
  { value: 'monitor', label: 'Monitor' },
  { value: 'hardware_key', label: 'Hardware key' },
  { value: 'other', label: 'Other' },
];

const assetsPage = z.object({
  data: z.array(assetSchema),
  page: z.object({ total: z.number().nullish(), next_cursor: z.string().nullish() }).default({}),
  summary: z
    .object({
      total: z.number().nullish(),
      assigned: z.number().nullish(),
      in_repair: z.number().nullish(),
      ack_pending: z.number().nullish(),
    })
    .nullish(),
});
export type AssetsPage = z.infer<typeof assetsPage>;

export function useAssets(params: { q: string; status: string; page: number; limit: number }) {
  return useQuery({
    queryKey: ['assets', 'list', params],
    placeholderData: (p) => p,
    queryFn: () =>
      api.get('/admin/assets', {
        query: {
          q: params.q || undefined,
          status: params.status || undefined,
          page: params.page,
          limit: params.limit,
        },
        schema: assetsPage,
      }),
  });
}

export const unreturnedSchema = z.object({
  id: z.string(),
  person: z.string().nullish(),
  name: z.string().nullish(),
  department: z.string().nullish(),
  department_path: z.string().nullish(),
  devices: z.array(z.string()).nullish(),
  device_count: z.number().nullish(),
  left_on: z.string().nullish(),
  status: z.string().nullish(),
});
export type Unreturned = z.infer<typeof unreturnedSchema>;
export function useUnreturned() {
  return useQuery({
    queryKey: ['assets', 'unreturned'],
    queryFn: async () =>
      (await api.get('/admin/assets/unreturned', { schema: listOf(unreturnedSchema) })).data,
  });
}

export const stocktakeSchema = z.object({
  id: z.string(),
  name: z.string().nullish(),
  status: z.string().default('in_progress'),
  location: z.string().nullish(),
  due_date: z.string().nullish(),
  started_at: z.string().nullish(),
  counted: z.number().nullish(),
  expected: z.number().nullish(),
  missing: z.number().nullish(),
});
export type Stocktake = z.infer<typeof stocktakeSchema>;
export function useStocktakes() {
  return useQuery({
    queryKey: ['assets', 'stocktakes'],
    queryFn: async () =>
      (await api.get('/admin/assets/stocktakes', { schema: listOf(stocktakeSchema) })).data,
  });
}

export interface NewAsset {
  asset_tag: string;
  model: string;
  serial: string;
  type: string;
  condition: string;
  location: string;
}

export function useAssetMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['assets'] });
  return {
    create: useMutation({ mutationFn: (b: NewAsset) => post('/admin/assets', b), onSuccess: done }),
    assign: useMutation({
      mutationFn: ({ id, employee_id }: { id: string; employee_id: string }) =>
        post(`/admin/assets/${id}/assign`, { employee_id }),
      onSuccess: done,
    }),
    ret: useMutation({
      mutationFn: ({ id }: { id: string }) => post(`/admin/assets/${id}/return`, {}),
      onSuccess: done,
    }),
    retire: useMutation({
      mutationFn: ({ id, reason }: { id: string; reason: string }) =>
        post(`/admin/assets/${id}/retire`, { reason }),
      onSuccess: done,
    }),
    startStocktake: useMutation({
      mutationFn: (b: { name: string; location?: string }) =>
        post('/admin/assets/stocktakes', b, oneOf(stocktakeSchema)),
      onSuccess: done,
    }),
    scan: useMutation({
      mutationFn: ({ id, asset_tag }: { id: string; asset_tag: string }) =>
        post(`/admin/assets/stocktakes/${id}/scan`, { asset_tag }),
      onSuccess: done,
    }),
    complete: useMutation({
      mutationFn: ({ id }: { id: string }) => post(`/admin/assets/stocktakes/${id}/complete`, {}),
      onSuccess: done,
    }),
  };
}
export type { Query };
