import { z } from 'zod';

export const LINK_STATES = ['not_linked', 'pending', 'active', 'suspended', 'deleted'] as const;
export type LinkState = (typeof LINK_STATES)[number];

const state = z
  .string()
  .nullish()
  .transform((v): LinkState => ((LINK_STATES as readonly string[]).includes(v ?? '') ? (v as LinkState) : 'not_linked'));

/** One org-available app as the signed-in employee sees it (GET /me/apps). */
export const myAppSchema = z
  .object({
    provider: z.string(),
    name: z.string().nullish(),
    available: z.boolean().nullish(),
    link_mode: z.string().nullish(),
    state,
    external_id: z.string().nullish(),
    linked_at: z.string().nullish(),
  })
  .transform((a) => ({
    provider: a.provider,
    name: a.name ?? a.provider,
    available: a.available !== false,
    mode: a.link_mode === 'handle' ? ('handle' as const) : ('email' as const),
    state: a.state,
    externalId: a.external_id ?? null,
    linkedAt: a.linked_at ?? null,
  }));
export type MyApp = z.infer<typeof myAppSchema>;

export const STATE_CHIP = {
  not_linked: { label: 'Not linked', kind: 'neutral' },
  pending: { label: 'Pending HR confirmation', kind: 'warn' },
  active: { label: 'Connected', kind: 'good' },
  suspended: { label: 'Suspended', kind: 'bad' },
  deleted: { label: 'Not linked', kind: 'neutral' },
} as const;

/** Apps that count toward "connected": the person holds a live account. */
export const isConnected = (a: MyApp) => a.state === 'active';
/** The person can start (or restart) a link. */
export const canLink = (a: MyApp) => a.state === 'not_linked' || a.state === 'deleted';

export const handleFormSchema = z.object({
  handle: z
    .string()
    .trim()
    .min(1, 'Enter your username')
    .max(100, 'That username is too long')
    .regex(/^[A-Za-z0-9][A-Za-z0-9._@+-]*$/, 'Use letters, numbers and . _ @ + - only, starting with a letter or number'),
});

// ---- admin ----

export const coverageSchema = z
  .object({
    provider: z.string(),
    name: z.string().nullish(),
    link_mode: z.string().nullish(),
    active: z.number().nullish(),
    pending: z.number().nullish(),
    not_linked: z.number().nullish(),
    total: z.number().nullish(),
  })
  .transform((c) => ({
    provider: c.provider,
    name: c.name ?? c.provider,
    mode: c.link_mode === 'handle' ? ('handle' as const) : ('email' as const),
    active: c.active ?? 0,
    pending: c.pending ?? 0,
    notLinked: c.not_linked ?? 0,
    total: c.total ?? (c.active ?? 0) + (c.pending ?? 0) + (c.not_linked ?? 0),
  }));
export type Coverage = z.infer<typeof coverageSchema>;

export const LINK_RESULTS = ['linked', 'already', 'not_found', 'unsupported', 'skipped', 'error'] as const;
export type LinkResult = (typeof LINK_RESULTS)[number];

export const RESULT_CHIP: Record<LinkResult, { label: string; kind: 'good' | 'info' | 'warn' | 'neutral' | 'bad' }> = {
  linked: { label: 'Will link', kind: 'good' },
  already: { label: 'Already linked', kind: 'neutral' },
  not_found: { label: 'No account found', kind: 'warn' },
  unsupported: { label: 'Needs a username', kind: 'info' },
  skipped: { label: 'Skipped', kind: 'neutral' },
  error: { label: 'App error, retry later', kind: 'bad' },
};

const rowSchema = z.object({
  employee_id: z.string(),
  name: z.string().nullish(),
  provider: z.string(),
  result: z.string(),
  external_id: z.string().nullish(),
  error: z.string().nullish(),
});
const summarySchema = z
  .object({
    truncated: z.boolean().nullish(),
    employees: z.number().nullish(),
    remaining: z.number().nullish(),
    next_after: z.string().nullish(),
  })
  .catchall(z.unknown())
  .nullish();

/** `{data: rows, summary}`; the rows may also arrive under `rows`. */
export const linkExistingSchema = z
  .object({ data: z.array(rowSchema).nullish(), rows: z.array(rowSchema).nullish(), summary: summarySchema })
  .transform((r) => {
    const rows = (r.data ?? r.rows ?? []).map((x) => ({
      employeeId: x.employee_id,
      name: x.name ?? x.employee_id,
      provider: x.provider,
      result: x.result,
      externalId: x.external_id ?? null,
      error: x.error ?? null,
    }));
    const raw = (r.summary ?? {}) as Record<string, unknown>;
    const summary = {} as Record<LinkResult, number>;
    for (const k of LINK_RESULTS)
      summary[k] = typeof raw[k] === 'number' ? (raw[k] as number) : rows.filter((x) => x.result === k).length;
    return {
      rows,
      summary,
      truncated: r.summary?.truncated === true,
      employees: r.summary?.employees ?? null,
      /** Employee and app pairs not attempted because the time budget ran out: run again to continue. */
      remaining: r.summary?.remaining ?? 0,
      nextAfter: r.summary?.next_after ?? null,
    };
  });
export type LinkExisting = z.infer<typeof linkExistingSchema>;

export const linkInvitesSchema = z
  .object({
    invited: z.number().nullish(),
    skipped: z.number().nullish(),
    reasons: z.record(z.string(), z.number()).nullish(),
  })
  .transform((r) => ({ invited: r.invited ?? 0, skipped: r.skipped ?? 0, reasons: r.reasons ?? {} }));

export const personAccountSchema = z
  .object({
    id: z.string(),
    provider: z.string(),
    name: z.string().nullish(),
    state,
    external_id: z.string().nullish(),
    last_action_at: z.string().nullish(),
    can_disable: z.boolean().nullish(),
    handle: z.string().nullish(),
    profile_url: z.string().nullish(),
  })
  .transform((a) => ({
    id: a.id,
    provider: a.provider,
    name: a.name ?? a.provider,
    state: a.state,
    externalId: a.external_id ?? null,
    lastActionAt: a.last_action_at ?? null,
    canDisable: a.can_disable !== false,
    handle: a.handle ?? null,
    profileUrl: a.profile_url ?? null,
  }));
export type PersonAccount = z.infer<typeof personAccountSchema>;
