import { z } from 'zod';
import { pageMetaSchema } from '@/lib/schemas';

const id = z.union([z.string(), z.number()]).transform(String);
const label = z.union([z.string(), z.object({ name: z.string() }).transform((o) => o.name)]);

export type PolicyState = 'acknowledged' | 'pending' | 'none';

const base = {
  id,
  title: z.string(),
  category: label.nullish(),
  owner: label.nullish(),
  version: z.union([z.string(), z.number()]).transform(String).nullish(),
  updated_at: z.string().nullish(),
  status: z.string().nullish(),
  summary: z.string().nullish(),
  requires_acknowledgement: z.boolean().default(false),
  acknowledged: z.boolean().nullish(),
  acknowledged_at: z.string().nullish(),
  due_date: z.string().nullish(),
};

function withState<
  T extends {
    status?: string | null;
    requires_acknowledgement: boolean;
    acknowledged?: boolean | null;
    acknowledged_at?: string | null;
  },
>(p: T) {
  const done =
    Boolean(p.acknowledged_at) || p.acknowledged === true || /^acknowledged$/i.test(p.status ?? '');
  const state: PolicyState = done ? 'acknowledged' : p.requires_acknowledgement ? 'pending' : 'none';
  return { ...p, state };
}

export const policySchema = z.object(base).transform(withState);
export type Policy = z.infer<typeof policySchema>;

export const policyDetailSchema = z
  .object({
    ...base,
    body: z.string().nullish(),
    file_url: z.string().nullish(),
    file_name: z.string().nullish(),
    versions: z
      .array(
        z.object({
          id: id.nullish(),
          version: z.union([z.string(), z.number()]).transform(String),
          published_at: z.string().nullish(),
          summary: z.string().nullish(),
        }),
      )
      .default([]),
  })
  .transform(withState);
export type PolicyDetail = z.infer<typeof policyDetailSchema>;

export const policyPageSchema = z.object({ data: z.array(policySchema), page: pageMetaSchema.default({}) });
