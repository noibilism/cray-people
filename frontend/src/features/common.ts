import { z } from 'zod';

export const idem = (): string =>
  typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `idem-${Date.now()}-${Math.random().toString(36).slice(2)}`;

/** Lenient string-or-null helper used across the admin schemas. */
export const str = z.string().nullish();
export const num = z.number().nullish();

export const listOf = <T extends z.ZodType>(item: T) =>
  z.object({
    data: z.array(item),
    page: z
      .object({
        next_cursor: z.string().nullish(),
        total: z.number().nullish(),
        page: z.number().nullish(),
        limit: z.number().nullish(),
      })
      .default({}),
  });

export const bareList = <T extends z.ZodType>(item: T) =>
  z
    .union([z.array(item), z.object({ data: z.array(item) }).transform((x) => x.data)])
    .transform((x) => x as z.infer<T>[]);
