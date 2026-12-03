'use client';

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf, newKey, post } from '@/features/ops/http';

export interface ProviderMeta {
  id: string;
  name: string;
  description: string;
  letter: string;
  /** Non-secret settings asked on connect */
  config: { key: string; label: string; placeholder?: string; url?: boolean }[];
  tokenLabel: string;
}

/** Providers from the API contract. Used to show every app, connected or not. */
export const PROVIDERS: ProviderMeta[] = [
  {
    id: 'google_workspace',
    name: 'Google Workspace',
    description: 'Email, calendar, Drive',
    letter: 'G',
    tokenLabel: 'Service account key',
    config: [{ key: 'domain', label: 'Primary domain', placeholder: 'crayfinance.com' }],
  },
  {
    id: 'slack',
    name: 'Slack',
    description: 'Messaging and channels',
    letter: 'S',
    tokenLabel: 'Bot token',
    config: [],
  },
  {
    id: 'jira',
    name: 'Jira and Confluence',
    description: 'Projects and wiki',
    letter: 'J',
    tokenLabel: 'API token',
    config: [{ key: 'site_url', label: 'Site URL', placeholder: 'https://company.atlassian.net', url: true }],
  },
  {
    id: 'github',
    name: 'GitHub',
    description: 'Code, org and teams',
    letter: 'G',
    tokenLabel: 'Access token',
    config: [{ key: 'org', label: 'Organisation', placeholder: 'cray-finance' }],
  },
  {
    id: 'gitlab',
    name: 'GitLab',
    description: 'Code and CI',
    letter: 'G',
    tokenLabel: 'Access token',
    config: [{ key: 'group', label: 'Top-level group', placeholder: 'cray/internal' }],
  },
  {
    id: 'zoho_books',
    name: 'Zoho Books',
    description: 'Accounting and journals',
    letter: 'Z',
    tokenLabel: 'Client secret',
    config: [{ key: 'organization_id', label: 'Organisation ID' }],
  },
  {
    id: 'microsoft_365',
    name: 'Microsoft 365',
    description: 'Email, Teams, SharePoint',
    letter: 'M',
    tokenLabel: 'Client secret',
    config: [{ key: 'tenant_id', label: 'Directory (tenant) ID' }],
  },
  {
    id: 'notion',
    name: 'Notion',
    description: 'Docs and wikis',
    letter: 'N',
    tokenLabel: 'Integration token',
    config: [],
  },
  {
    id: 'figma',
    name: 'Figma',
    description: 'Design files',
    letter: 'F',
    tokenLabel: 'Access token',
    config: [{ key: 'team_id', label: 'Team ID' }],
  },
  {
    id: 'zoom',
    name: 'Zoom',
    description: 'Video meetings',
    letter: 'Z',
    tokenLabel: 'Client secret',
    config: [{ key: 'account_id', label: 'Account ID' }],
  },
  {
    id: 'aws_iam',
    name: 'AWS IAM Identity Center',
    description: 'Cloud access',
    letter: 'A',
    tokenLabel: 'Secret access key',
    config: [{ key: 'region', label: 'Region', placeholder: 'eu-west-1' }],
  },
];

export const providerName = (id: string) => PROVIDERS.find((p) => p.id === id)?.name ?? id;

export const appSchema = z.object({
  provider: z.string(),
  name: z.string().nullish(),
  status: z.string().default('disconnected'),
  simulated: z.boolean().nullish(),
  mode: z.string().nullish(),
  last_sync_at: z.string().nullish(),
  failures: z.number().nullish(),
  accounts: z.number().nullish(),
});
export type App = z.infer<typeof appSchema>;

export const isSimulated = (a: App) =>
  a.simulated === true || a.mode === 'simulated' || a.status === 'simulated';
export const isLinked = (a: App) =>
  ['connected', 'simulated', 'failing', 'failed', 'error', 'expired', 'sync_failed'].includes(a.status);
export const needsAttention = (a: App) =>
  ['failing', 'failed', 'error', 'expired', 'sync_failed'].includes(a.status);

export const appStatusMap = {
  connected: { label: 'Connected', kind: 'good' },
  simulated: { label: 'Connected (simulated)', kind: 'good' },
  disconnected: { label: 'Available', kind: 'neutral' },
  not_connected: { label: 'Available', kind: 'neutral' },
  failing: { label: 'Sync failed', kind: 'bad' },
  failed: { label: 'Sync failed', kind: 'bad' },
  error: { label: 'Sync failed', kind: 'bad' },
  sync_failed: { label: 'Sync failed', kind: 'bad' },
  expired: { label: 'Re-authorise', kind: 'warn' },
  manual: { label: 'Manual task', kind: 'info' },
} as const;

const appsEnvelope = z.union([
  z.object({
    data: z.array(appSchema),
    summary: z
      .object({
        accounts_managed: z.number().nullish(),
        provisioned_this_month: z.number().nullish(),
        failures: z.number().nullish(),
      })
      .nullish(),
  }),
  z.array(appSchema).transform((data) => ({ data, summary: null })),
]);

export function useApps() {
  return useQuery({
    queryKey: ['integrations', 'apps'],
    queryFn: () => api.get('/admin/integrations/apps', { schema: appsEnvelope }),
  });
}

export interface ConnectInput {
  provider: string;
  token: string;
  config: Record<string, string>;
}

export const testResultSchema = z.object({ ok: z.boolean().nullish(), message: z.string().nullish() });

export function useAppMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['integrations'] });
  return {
    connect: useMutation({
      mutationFn: ({ provider, token, config }: ConnectInput) =>
        post(
          `/admin/integrations/apps/${provider}/connect`,
          { token, config },
          oneOf(appSchema.partial().extend({ provider: z.string().optional() })).optional(),
        ),
      onSuccess: done,
    }),
    test: useMutation({
      mutationFn: (provider: string) =>
        api.post(`/admin/integrations/apps/${provider}/test`, undefined, {
          idempotencyKey: newKey(),
          schema: oneOf(testResultSchema).optional(),
        }),
      onSuccess: done,
    }),
    disconnect: useMutation({
      mutationFn: (provider: string) => post(`/admin/integrations/apps/${provider}/disconnect`, {}),
      onSuccess: done,
    }),
  };
}

// ---- access packs ----
export const packAppSchema = z.object({
  provider: z.string(),
  grants: z.string().nullish(),
  approval_required: z.boolean().nullish(),
});
export const packSchema = z.object({
  id: z.string(),
  name: z.string(),
  department: z.string().nullish(),
  entity: z.string().nullish(),
  grade: z.string().nullish(),
  auto_assign: z.boolean().nullish(),
  baseline: z.boolean().nullish(),
  people_count: z.number().nullish(),
  apps: z
    .array(packAppSchema)
    .nullish()
    .transform((v) => v ?? []),
});
export type Pack = z.infer<typeof packSchema>;
export type PackApp = z.infer<typeof packAppSchema>;

export function usePacks() {
  return useQuery({
    queryKey: ['integrations', 'packs'],
    queryFn: async () =>
      (await api.get('/admin/integrations/access-packs', { schema: listOf(packSchema) })).data,
  });
}
export interface PackInput {
  name: string;
  department: string;
  entity: string;
  grade: string;
  auto_assign: boolean;
  apps: PackApp[];
}
export function usePackMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['integrations', 'packs'] });
  return {
    create: useMutation({
      mutationFn: (b: PackInput) => post('/admin/integrations/access-packs', b, oneOf(packSchema)),
      onSuccess: done,
    }),
    update: useMutation({
      mutationFn: ({ id, b }: { id: string; b: PackInput }) =>
        api.patch(`/admin/integrations/access-packs/${id}`, b, {
          idempotencyKey: newKey(),
          schema: oneOf(packSchema),
        }),
      onSuccess: done,
    }),
  };
}

export const isBaseline = (p: Pack) => p.baseline === true || /baseline|everyone/i.test(p.name);

// ---- activity ----
export const activitySchema = z.object({
  id: z.string(),
  at: z.string().nullish(),
  person: z.string().nullish(),
  app: z.string().nullish(),
  provider: z.string().nullish(),
  action: z.string().nullish(),
  detail: z.string().nullish(),
  status: z.string().default('done'),
  trigger: z.string().nullish(),
});
export type Activity = z.infer<typeof activitySchema>;

export const activityStatusMap = {
  done: { label: 'Done', kind: 'good' },
  success: { label: 'Success', kind: 'good' },
  simulated: { label: 'Simulated', kind: 'info' },
  failed: { label: 'Failed', kind: 'bad' },
  awaiting_approval: { label: 'Awaiting approval', kind: 'warn' },
  manual: { label: 'Manual', kind: 'info' },
  queued: { label: 'Queued', kind: 'info' },
  retried: { label: 'Retried', kind: 'info' },
} as const;

export function useActivity(filters: { q: string; status: string; app: string; days: string }) {
  return useInfiniteQuery({
    queryKey: ['integrations', 'activity', filters],
    initialPageParam: '',
    queryFn: ({ pageParam }) => {
      const from = filters.days
        ? new Date(Date.now() - Number(filters.days) * 86_400_000).toISOString()
        : undefined;
      return api.get('/admin/integrations/activity', {
        query: {
          q: filters.q || undefined,
          status: filters.status || undefined,
          app: filters.app || undefined,
          from,
          cursor: pageParam || undefined,
          limit: 25,
        },
        schema: listOf(activitySchema),
      });
    },
    getNextPageParam: (last) => last.page.next_cursor ?? undefined,
  });
}
export function useRetry() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => post(`/admin/integrations/activity/${id}/retry`, {}),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['integrations'] }),
  });
}

export const manualTaskSchema = z.object({
  id: z.string(),
  title: z.string(),
  app: z.string().nullish(),
  provider: z.string().nullish(),
  person: z.string().nullish(),
  status: z.string().default('open'),
  due_date: z.string().nullish(),
});
export type ManualTask = z.infer<typeof manualTaskSchema>;
export function useManualTasks() {
  return useQuery({
    queryKey: ['integrations', 'manual-tasks'],
    queryFn: async () =>
      (await api.get('/admin/integrations/manual-tasks', { schema: listOf(manualTaskSchema) })).data,
  });
}
export function useManualTaskMutations() {
  const qc = useQueryClient();
  const done = () => qc.invalidateQueries({ queryKey: ['integrations', 'manual-tasks'] });
  return {
    create: useMutation({
      mutationFn: (b: { title: string; provider: string; due_date: string | null }) =>
        post('/admin/integrations/manual-tasks', b),
      onSuccess: done,
    }),
    complete: useMutation({
      mutationFn: (id: string) => post(`/admin/integrations/manual-tasks/${id}/complete`, {}),
      onSuccess: done,
    }),
  };
}
