'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { downloadFrom, listOf, newKey, post, slug } from '@/features/ops/http';

export const FORMATS = ['csv', 'xlsx', 'pdf'] as const;
export type Format = (typeof FORMATS)[number];

const formats = z
  .array(z.string())
  .nullish()
  .transform((v) => v ?? []);

export const reportSchema = z.object({
  id: z.string(),
  name: z.string(),
  category: z.string().nullish(),
  last_run_at: z.string().nullish(),
  owner: z.string().nullish(),
  formats,
  description: z.string().nullish(),
});
export type Report = z.infer<typeof reportSchema>;

export const runSchema = z
  .object({
    id: z.string().nullish(),
    job_id: z.string().nullish(),
    report_id: z.string().nullish(),
    report_name: z.string().nullish(),
    name: z.string().nullish(),
    actor: z.string().nullish(),
    user: z.string().nullish(),
    at: z.string().nullish(),
    created_at: z.string().nullish(),
    format: z.string().nullish(),
    status: z.string().nullish(),
    rows: z.union([z.number(), z.array(z.unknown())]).nullish(),
    row_count: z.number().nullish(),
    sensitive: z.boolean().nullish(),
    download_url: z.string().nullish(),
    formats: z.array(z.string()).nullish(),
  })
  .transform((r) => ({
    id: r.id ?? r.job_id ?? '',
    reportId: r.report_id ?? null,
    name: r.report_name ?? r.name ?? 'Report',
    actor: r.actor ?? r.user ?? '',
    at: r.at ?? r.created_at ?? null,
    format: r.format ?? null,
    status: r.status ?? 'completed',
    rowCount:
      r.row_count ?? (typeof r.rows === 'number' ? r.rows : Array.isArray(r.rows) ? r.rows.length : null),
    sensitive: r.sensitive ?? false,
    formats: r.formats ?? [],
  }));
export type Run = z.infer<typeof runSchema>;

export const runStatusMap = {
  completed: { label: 'Ready', kind: 'good' },
  done: { label: 'Ready', kind: 'good' },
  success: { label: 'Ready', kind: 'good' },
  queued: { label: 'Preparing', kind: 'info' },
  running: { label: 'Preparing', kind: 'info' },
  failed: { label: 'Failed', kind: 'bad' },
} as const;

export const scheduleSchema = z.object({
  id: z.string(),
  name: z.string().nullish(),
  report_name: z.string().nullish(),
  frequency: z.string(),
  day: z.union([z.string(), z.number()]).nullish(),
  time: z.string().nullish(),
  recipients: z
    .array(z.string())
    .nullish()
    .transform((v) => v ?? []),
  format: z.string().nullish(),
  next_run_at: z.string().nullish(),
});
export type Schedule = z.infer<typeof scheduleSchema>;

export const columnSchema = z.object({
  key: z.string(),
  label: z.string(),
  sensitive: z.boolean().nullish(),
  pay: z.boolean().nullish(),
  type: z.string().nullish(),
});
export const datasetSchema = z.object({
  id: z.string(),
  label: z.string().nullish(),
  name: z.string().nullish(),
  columns: z.array(columnSchema).default([]),
});
export type Dataset = z.infer<typeof datasetSchema>;
export type DsColumn = z.infer<typeof columnSchema>;

const PAY_KEY = /salary|gross|net_pay|\bnet\b|paye|pension|nhf|nsitf|bank|employer_cost|bonus|deduction|tax/i;
/** Pay columns need payroll:read. The API omits them too; this keeps them out of the picker. */
export const isPayColumn = (c: DsColumn) =>
  c.sensitive === true || c.pay === true || PAY_KEY.test(c.key) || PAY_KEY.test(c.label);

export interface FilterRow {
  column: string;
  op: string;
  value: string;
}
export interface Definition {
  dataset: string;
  columns: string[];
  filters: { column: string; op: string; value: string }[];
  group_by?: string;
  sort_by?: string;
  sort_dir?: 'asc' | 'desc';
  formats?: string[];
}

export const previewSchema = z
  .object({
    columns: z.array(z.object({ key: z.string(), label: z.string().nullish() })).nullish(),
    rows: z.array(z.union([z.record(z.string(), z.unknown()), z.array(z.unknown())])).default([]),
    total: z.number().nullish(),
    masked: z.array(z.string()).nullish(),
  })
  .transform((p) => ({ ...p, columns: p.columns ?? [] }));
export type Preview = z.infer<typeof previewSchema>;

export function useLibrary() {
  return useQuery({
    queryKey: ['reports', 'library'],
    queryFn: async () => (await api.get('/admin/reports/library', { schema: listOf(reportSchema) })).data,
  });
}
export function useRuns(opts: { poll?: boolean } = {}) {
  return useQuery({
    queryKey: ['reports', 'runs'],
    refetchInterval: (q) =>
      opts.poll && (q.state.data ?? []).some((r) => r.status === 'queued' || r.status === 'running')
        ? 4000
        : false,
    queryFn: async () =>
      (await api.get('/admin/reports/runs', { query: { limit: 10 }, schema: listOf(runSchema) })).data,
  });
}
export function useSchedules() {
  return useQuery({
    queryKey: ['reports', 'schedules'],
    queryFn: async () => (await api.get('/admin/reports/schedules', { schema: listOf(scheduleSchema) })).data,
  });
}
export function useDatasets() {
  return useQuery({
    queryKey: ['reports', 'datasets'],
    staleTime: 5 * 60_000,
    queryFn: async () => (await api.get('/admin/reports/datasets', { schema: listOf(datasetSchema) })).data,
  });
}

export function useRunReport() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { report_id: string } | { definition: Definition }) =>
      post('/admin/reports/run', body, oneOf(runSchema)),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['reports', 'runs'] }),
  });
}
export function usePreview() {
  return useMutation({
    mutationFn: (definition: Definition) =>
      post('/admin/reports/preview', { definition }, oneOf(previewSchema)),
  });
}
export function useSaveDefinition() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, definition }: { name: string; definition: Definition }) =>
      post(
        '/admin/reports/definitions',
        { name, definition },
        oneOf(z.object({ id: z.string() }).passthrough()),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['reports', 'library'] }),
  });
}

export interface ScheduleInput {
  report_id?: string;
  definition_id?: string;
  frequency: string;
  day: string;
  time: string;
  recipients: string[];
  format: string;
}
export function useScheduleMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['reports', 'schedules'] });
  return {
    create: useMutation({
      mutationFn: (b: ScheduleInput) => post('/admin/reports/schedules', b),
      onSuccess: done,
    }),
    remove: useMutation({
      mutationFn: (id: string) => api.delete(`/admin/reports/schedules/${id}`, { idempotencyKey: newKey() }),
      onSuccess: done,
    }),
  };
}

export async function downloadRun(run: Run, fmt: string) {
  await downloadFrom(`/admin/reports/runs/${run.id}/download`, `${slug(run.name)}.${fmt}`, { format: fmt });
}

export const FREQUENCIES = [
  { value: 'daily', label: 'Daily' },
  { value: 'weekly', label: 'Weekly' },
  { value: 'monthly', label: 'Monthly' },
];
