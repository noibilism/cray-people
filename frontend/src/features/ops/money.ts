import { z } from 'zod';
import { formatMoney } from '@/lib/format';

/** Money may arrive as minor units, `{amount, currency}` or `{amount_minor, currency}`. */
export const moneyish = z
  .union([
    z.number(),
    z.object({
      amount: z.number().nullish(),
      amount_minor: z.number().nullish(),
      currency: z.string().nullish(),
    }),
  ])
  .nullish();
export type Moneyish = z.infer<typeof moneyish>;

export interface Amount {
  minor: number;
  currency: string | undefined;
}

export function toAmount(v: Moneyish, currency?: string | null): Amount | null {
  if (v === null || v === undefined) return null;
  if (typeof v === 'number') return { minor: v, currency: currency ?? undefined };
  const minor = v.amount_minor ?? v.amount;
  if (minor === null || minor === undefined) return null;
  return { minor, currency: v.currency ?? currency ?? undefined };
}

/** Money text. The currency always comes from data; when absent only the number is shown. */
export function moneyText(v: Moneyish, currency?: string | null): string {
  const a = toAmount(v, currency);
  if (!a) return '-';
  if (!a.currency) return new Intl.NumberFormat('en-NG').format(a.minor / 100);
  return formatMoney(a.minor, a.currency);
}

/** Sum amounts per currency. */
export function sumByCurrency(items: (Amount | null)[]): Record<string, number> {
  const out: Record<string, number> = {};
  for (const a of items) {
    if (!a) continue;
    const k = a.currency ?? '';
    out[k] = (out[k] ?? 0) + a.minor;
  }
  return out;
}

export function totalsText(t: Record<string, number>): { main: string; more: number } {
  const keys = Object.keys(t).sort((a, b) => (t[b] ?? 0) - (t[a] ?? 0));
  const first = keys[0];
  if (first === undefined) return { main: '-', more: 0 };
  const main = first ? formatMoney(t[first] ?? 0, first) : String((t[first] ?? 0) / 100);
  return { main, more: keys.length - 1 };
}
