import { z } from 'zod';
import { api } from '@/lib/api';
import { pageMetaSchema } from '@/lib/schemas';

/** Fresh idempotency key for one user intent. */
export const newKey = (): string =>
  typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `k-${Date.now()}-${Math.random().toString(36).slice(2)}`;

export interface Listed<T> {
  data: T[];
  page: { next_cursor?: string | null | undefined; total?: number | null | undefined };
}

/** `{data, page}` lists, also tolerating a bare array. */
export function listOf<T extends z.ZodType>(item: T) {
  const paged = z.object({ data: z.array(item), page: pageMetaSchema.default({}) });
  const bare = z.array(item).transform((data) => ({ data, page: {} }));
  return z.union([paged, bare]) as unknown as z.ZodType<Listed<z.infer<T>>>;
}

export type Query = Record<string, string | number | boolean | null | undefined>;

/** Remove empty params so they never reach the URL. */
export function clean(q: Query): Query {
  return Object.fromEntries(Object.entries(q).filter(([, v]) => v !== '' && v !== undefined && v !== null));
}

export function post<T = unknown>(path: string, body?: unknown, schema?: z.ZodType<T>) {
  return api.post<T>(path, body, { idempotencyKey: newKey(), schema });
}

/** Save a Blob as a file download without navigating. */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
}

/** Download from an API path. Handles a file body or a `{url}` signed-link JSON body. */
export async function downloadFrom(path: string, filename: string, query?: Query) {
  const blob = await api.get<Blob>(path, { query: query ? clean(query) : undefined, responseType: 'blob' });
  if (blob.type.includes('json')) {
    try {
      const j = JSON.parse(await blob.text()) as { url?: string; data?: { url?: string } };
      const url = j.url ?? j.data?.url;
      if (url && /^https?:\/\/|^\//.test(url)) {
        const a = document.createElement('a');
        a.href = url;
        a.download = filename;
        a.rel = 'noopener noreferrer';
        document.body.appendChild(a);
        a.click();
        a.remove();
        return;
      }
    } catch {
      /* fall through: treat as a file */
    }
  }
  saveBlob(blob, filename);
}

const FORMULA = /^[=+\-@\t\r]/;
/** CSV cell with quoting and spreadsheet formula neutralising. */
export function csvCell(v: unknown): string {
  let s = v === null || v === undefined ? '' : String(v);
  if (FORMULA.test(s)) s = `'${s}`;
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function toCsv(headers: string[], rows: unknown[][]): string {
  return [headers, ...rows].map((r) => r.map(csvCell).join(',')).join('\r\n');
}

export function downloadCsv(filename: string, headers: string[], rows: unknown[][]) {
  saveBlob(new Blob([toCsv(headers, rows)], { type: 'text/csv;charset=utf-8' }), filename);
}

/** Humanise a snake_case token. */
export function humanize(s: string | null | undefined): string {
  if (!s) return '';
  const t = s.replace(/[_-]+/g, ' ').trim();
  return t.charAt(0).toUpperCase() + t.slice(1);
}

export function slug(s: string): string {
  return (
    s
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '') || 'export'
  );
}
