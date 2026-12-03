export const DEFAULT_TZ = 'Africa/Lagos';
export const DEFAULT_LOCALE = 'en-NG';

/** Number of minor-unit digits for a currency (NGN 2, JPY 0, KWD 3). */
export function minorDigits(currency: string): number {
  try {
    return (
      new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ??
      2
    );
  } catch {
    return 2;
  }
}

export interface MoneyOptions {
  locale?: string;
  /** Drop the decimals when they are zero. */
  compact?: boolean;
  /** Show the ISO code instead of the symbol (useful where symbols are ambiguous). */
  code?: boolean;
}

/** Money is always integer minor units + ISO currency. Never floats. */
export function formatMoney(
  minor: number | bigint | null | undefined,
  currency: string,
  opts: MoneyOptions = {},
): string {
  if (minor === null || minor === undefined) return '-';
  const digits = minorDigits(currency);
  const factor = 10 ** digits;
  const value = typeof minor === 'bigint' ? Number(minor) / factor : minor / factor;
  const hasFraction = digits > 0 && Math.round(Math.abs(Number(minor))) % factor !== 0;
  return new Intl.NumberFormat(opts.locale ?? DEFAULT_LOCALE, {
    style: 'currency',
    currency,
    currencyDisplay: opts.code ? 'code' : 'symbol',
    minimumFractionDigits: opts.compact && !hasFraction ? 0 : digits,
    maximumFractionDigits: digits,
  }).format(value);
}

/** Compact money for KPIs: ₦1.24B, KSh 3.2M. */
export function formatMoneyCompact(minor: number, currency: string, locale = DEFAULT_LOCALE): string {
  const value = minor / 10 ** minorDigits(currency);
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency,
    notation: 'compact',
    maximumFractionDigits: 2,
  }).format(value);
}

export function formatNumber(n: number | null | undefined, locale = DEFAULT_LOCALE): string {
  if (n === null || n === undefined || Number.isNaN(n)) return '-';
  return new Intl.NumberFormat(locale).format(n);
}

export function formatPercent(ratio: number | null | undefined, digits = 0, locale = DEFAULT_LOCALE): string {
  if (ratio === null || ratio === undefined || Number.isNaN(ratio)) return '-';
  return new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: digits,
    minimumFractionDigits: digits,
  }).format(ratio);
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let v = bytes;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

type DateInput = string | number | Date | null | undefined;

function toDate(d: DateInput): Date | null {
  if (d === null || d === undefined || d === '') return null;
  const date = d instanceof Date ? d : new Date(d);
  return Number.isNaN(date.getTime()) ? null : date;
}

export interface DateOptions {
  tz?: string;
  locale?: string;
}

/** 03 Dec 2026 in the tenant time zone (Africa/Lagos by default). */
export function formatDate(d: DateInput, opts: DateOptions = {}): string {
  const date = toDate(d);
  if (!date) return '-';
  return new Intl.DateTimeFormat(opts.locale ?? 'en-GB', {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
    timeZone: opts.tz ?? DEFAULT_TZ,
  }).format(date);
}

export function formatDateTime(d: DateInput, opts: DateOptions = {}): string {
  const date = toDate(d);
  if (!date) return '-';
  return new Intl.DateTimeFormat(opts.locale ?? 'en-GB', {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
    timeZone: opts.tz ?? DEFAULT_TZ,
  }).format(date);
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 31536000],
  ['month', 2592000],
  ['week', 604800],
  ['day', 86400],
  ['hour', 3600],
  ['minute', 60],
];

export function formatRelative(d: DateInput, now: Date = new Date()): string {
  const date = toDate(d);
  if (!date) return '-';
  const diff = Math.round((date.getTime() - now.getTime()) / 1000);
  const rtf = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });
  for (const [unit, secs] of UNITS) {
    if (Math.abs(diff) >= secs) return rtf.format(Math.round(diff / secs), unit);
  }
  return 'just now';
}

export function initials(name: string | null | undefined): string {
  if (!name) return '?';
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return '?';
  const first = parts[0]?.[0] ?? '';
  const last = parts.length > 1 ? (parts[parts.length - 1]?.[0] ?? '') : '';
  return (first + last).toUpperCase();
}

export function slugify(input: string): string {
  return input
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40);
}
