import { z } from 'zod';
import { pageOf } from '@/lib/schemas';
import { isApiError, errorMessage } from '@/lib/errors';
import { minorDigits } from '@/lib/format';

/** Idempotency key for one user intent. */
export function newKey(): string {
  const c = globalThis.crypto;
  if (c && typeof c.randomUUID === 'function') return c.randomUUID();
  return `k-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

/** Lists arrive as {data, page} (contract) but a bare array is tolerated. */
export function listOf<T extends z.ZodType>(item: T) {
  return z.preprocess((v) => (Array.isArray(v) ? { data: v } : v), pageOf(item));
}

/** Currencies a tenant may operate in. Data decides which one applies; this only feeds selects. */
export const CURRENCY_OPTIONS = ['NGN', 'GHS', 'KES', 'CAD', 'USD', 'EUR', 'GBP'] as const;

/** "25,000.50" -> minor units without float drift. Returns null when the text is not a money amount. */
export function toMinor(input: string, currency: string): number | null {
  const clean = input.trim().replace(/[,\s]/g, '');
  if (!/^\d+(\.\d+)?$/.test(clean)) return null;
  const digits = minorDigits(currency);
  const [whole = '0', frac = ''] = clean.split('.');
  if (frac.length > digits && /[1-9]/.test(frac.slice(digits))) return null;
  const padded = (frac + '0'.repeat(digits)).slice(0, digits);
  return Number(whole) * 10 ** digits + (padded ? Number(padded) : 0);
}

/** Minor units -> editable major-unit text. */
export function fromMinor(minor: number | null | undefined, currency: string): string {
  if (minor === null || minor === undefined) return '';
  const digits = minorDigits(currency);
  if (digits === 0) return String(minor);
  const s = String(Math.abs(minor)).padStart(digits + 1, '0');
  const out = `${s.slice(0, -digits)}.${s.slice(-digits)}`.replace(/\.?0+$/, '');
  return `${minor < 0 ? '-' : ''}${out}`;
}

/** Split an API error into per-field messages and a form-level message. */
export function splitApiError(e: unknown): { fields: Record<string, string>; form: string | null } {
  if (isApiError(e) && e.isValidation) {
    const fields = e.fieldErrors;
    if (Object.keys(fields).length > 0) return { fields, form: null };
  }
  return { fields: {}, form: errorMessage(e) };
}

export function fullName(p: { first_name?: string | null; last_name?: string | null; name?: string | null }) {
  const n = [p.first_name, p.last_name].filter(Boolean).join(' ').trim();
  return n || p.name || 'Unknown';
}

/** Normalise a free-form status into a snake_case key. */
export function statusKey(s: string | null | undefined): string {
  return (s ?? '')
    .trim()
    .toLowerCase()
    .replace(/[\s-]+/g, '_');
}

export function titleCase(s: string): string {
  const t = s.replace(/_/g, ' ').trim();
  return t.charAt(0).toUpperCase() + t.slice(1);
}

export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** CSV with quoting and formula-injection protection. */
export function toCsv(rows: (string | number | null | undefined)[][]): string {
  return rows
    .map((r) =>
      r
        .map((c) => {
          let v = c === null || c === undefined ? '' : String(c);
          if (/^[=+\-@\t\r]/.test(v)) v = `'${v}`;
          return /[",\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
        })
        .join(','),
    )
    .join('\n');
}
