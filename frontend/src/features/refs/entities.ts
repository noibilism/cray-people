import { z } from 'zod';
import { listOf } from '@/features/common';

// Shared by the entity picker hook (client) and the dashboard page (server prefetch), so both put the same shape
// under the same query key and the first paint needs no extra request.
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

export const ENTITY_OPTIONS_KEY = ['admin', 'entities', 'options'] as const;

/** Validates the /admin/entities list reply and maps it to picker options. */
export function parseEntityOptions(json: unknown): EntityOption[] {
  return listOf(entitySchema)
    .parse(json)
    .data.map((e) => ({
      id: e.id,
      name: e.name,
      code: e.code ?? undefined,
      currency: e.currency ?? undefined,
      country: e.country ?? undefined,
    }));
}
