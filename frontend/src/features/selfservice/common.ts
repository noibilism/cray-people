import { z } from 'zod';
import { pageOf } from '@/lib/schemas';
import { minorDigits } from '@/lib/format';

/** A list that may arrive as a bare array or as `{data, page}`. Always parsed to an array. */
export function listOf<T extends z.ZodType>(item: T): z.ZodType<z.infer<T>[]> {
  const arr = z.array(item);
  const paged = pageOf(item).transform((x) => x.data);
  return z.union([arr, paged]) as unknown as z.ZodType<z.infer<T>[]>;
}

export const newKey = (): string =>
  typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `k-${Date.now()}-${Math.random().toString(36).slice(2)}`;

/** Save a blob through a temporary link (downloads go through the API, never a stored token). */
export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

export const safeFileName = (s: string, ext: string): string =>
  `${
    s
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 60) || 'file'
  }.${ext}`;

/** "12500.50" in major units to integer minor units for the currency (no float drift). */
export function toMinor(input: string, currency: string): number | null {
  const s = input.trim().replace(/,/g, '');
  if (!/^\d+(\.\d+)?$/.test(s)) return null;
  const digits = minorDigits(currency);
  const [whole = '0', frac = ''] = s.split('.');
  if (frac.length > digits && /[1-9]/.test(frac.slice(digits))) return null;
  const padded = (frac + '0'.repeat(digits)).slice(0, digits);
  const n = Number(whole) * 10 ** digits + (padded ? Number(padded) : 0);
  return Number.isSafeInteger(n) ? n : null;
}

const pad = (n: number) => String(n).padStart(2, '0');
export const ymd = (d: Date): string =>
  `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
export const parseYmd = (s: string): Date => {
  const [y = 1970, m = 1, d = 1] = s.slice(0, 10).split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d));
};
/** Today as a Lagos calendar date. */
export function todayLagos(now: Date = new Date()): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone: 'Africa/Lagos' }).format(now);
}

/** Mon-Fri days between two ISO dates (inclusive), skipping public holidays. */
export function workingDays(start: string, end: string, holidays: ReadonlySet<string> = new Set()): number {
  if (!start || !end || end < start) return 0;
  let n = 0;
  for (let d = parseYmd(start); ymd(d) <= end; d = new Date(d.getTime() + 86_400_000)) {
    const dow = d.getUTCDay();
    if (dow !== 0 && dow !== 6 && !holidays.has(ymd(d))) n++;
  }
  return n;
}

export const fileTypeOk = (f: File, allowed: readonly string[], exts: readonly string[]): boolean => {
  const name = f.name.toLowerCase();
  return allowed.includes(f.type) && exts.some((e) => name.endsWith(e));
};
