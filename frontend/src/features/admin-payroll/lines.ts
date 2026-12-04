import { fromMinor, toMinor } from '@/features/workflow/util';
import type { LineBody } from './hooks';
import type { PayComponent, PayLine } from './schemas';

/** A line being edited: the component and what the person typed (an amount, or a percentage for percent components). */
export interface Draft {
  component: string;
  value: string;
}

export const isPercent = (c: PayComponent) => c.calc !== 'fixed';

export const calcLabel = (c: PayComponent) =>
  c.calc === 'fixed' ? 'Fixed amount' : c.calc === 'percent_basic' ? '% of basic' : '% of gross';

const bpToText = (bp: number) => String(bp / 100);

export function draftsFromLines(lines: PayLine[] | null | undefined, comps: PayComponent[], currency: string): Draft[] {
  const byId = new Map(comps.map((c) => [c.id, c]));
  const out: Draft[] = [];
  for (const l of lines ?? []) {
    const c = byId.get(l.component);
    if (!c) continue;
    out.push({ component: c.id, value: isPercent(c) ? bpToText(l.percent_bp ?? 0) : fromMinor(l.amount_minor ?? 0, currency) });
  }
  return out;
}

/** The components a new line may start from: basic pay first, with each component's default value. */
export function defaultDrafts(comps: PayComponent[], currency: string): Draft[] {
  const basic = comps.find((c) => c.is_basic);
  return basic ? [{ component: basic.id, value: defaultValue(basic, currency) }] : [];
}

export function defaultValue(c: PayComponent, currency: string): string {
  if (isPercent(c)) return c.default_bp ? bpToText(c.default_bp) : '';
  return c.default_minor ? fromMinor(c.default_minor, currency) : '';
}

function parsePercent(v: string): number | null {
  const t = v.trim().replace('%', '');
  if (!/^\d+(\.\d{1,2})?$/.test(t)) return null;
  const bp = Math.round(Number(t) * 100);
  return bp >= 0 && bp <= 10000 ? bp : null;
}

export type LinesResult = { lines: LineBody[]; errors: Record<string, string>; error: string | null };

/** Turn what was typed into the request body, with a message per line that cannot be read. */
export function linesFromDrafts(drafts: Draft[], comps: PayComponent[], currency: string): LinesResult {
  const byId = new Map(comps.map((c) => [c.id, c]));
  const lines: LineBody[] = [];
  const errors: Record<string, string> = {};
  let basic = 0;
  for (const d of drafts) {
    const c = byId.get(d.component);
    if (!c) continue;
    if (isPercent(c)) {
      const bp = parsePercent(d.value);
      if (bp === null) {
        errors[c.id] = 'Enter a percentage from 0 to 100';
        continue;
      }
      lines.push({ component: c.id, amount_minor: 0, percent_bp: bp });
    } else {
      const minor = d.value.trim() === '' ? 0 : toMinor(d.value, currency);
      if (minor === null) {
        errors[c.id] = 'Enter an amount';
        continue;
      }
      if (c.is_basic) basic = minor;
      lines.push({ component: c.id, amount_minor: minor, percent_bp: 0 });
    }
  }
  let error: string | null = null;
  if (Object.keys(errors).length === 0 && basic <= 0) error = 'Basic pay is required and must be above zero';
  return { lines, errors, error };
}

export interface Computed {
  rows: { id: string; minor: number }[];
  gross: number;
  deductions: number;
}

/** What the lines add up to now, so the person sees the gross as they type (mirrors the server's rules). */
export function computeDrafts(drafts: Draft[], comps: PayComponent[], currency: string): Computed {
  const byId = new Map(comps.map((c) => [c.id, c]));
  const parsed = linesFromDrafts(drafts, comps, currency);
  const val = new Map(parsed.lines.map((l) => [l.component, l]));
  let basic = 0;
  for (const d of drafts) {
    const c = byId.get(d.component);
    if (c?.is_basic) basic = val.get(c.id)?.amount_minor ?? 0;
  }
  let gross = basic;
  const rows: Computed['rows'] = [];
  for (const d of drafts) {
    const c = byId.get(d.component);
    const l = val.get(d.component);
    if (!c || !l) continue;
    if (c.is_basic) {
      rows.push({ id: c.id, minor: basic });
    } else if (c.kind === 'earning') {
      const m = c.calc === 'percent_basic' ? Math.floor((basic * l.percent_bp) / 10000) : l.amount_minor;
      gross += m;
      rows.push({ id: c.id, minor: m });
    }
  }
  let deductions = 0;
  for (const d of drafts) {
    const c = byId.get(d.component);
    const l = val.get(d.component);
    if (!c || !l || c.kind !== 'deduction') continue;
    const m =
      c.calc === 'percent_basic'
        ? Math.floor((basic * l.percent_bp) / 10000)
        : c.calc === 'percent_gross'
          ? Math.floor((gross * l.percent_bp) / 10000)
          : l.amount_minor;
    deductions += m;
    rows.push({ id: c.id, minor: m });
  }
  return { rows, gross, deductions };
}

export function sameLines(a: LineBody[], b: LineBody[]): boolean {
  if (a.length !== b.length) return false;
  const key = (l: LineBody) => `${l.component}:${l.amount_minor}:${l.percent_bp}`;
  const sb = new Set(b.map(key));
  return a.every((l) => sb.has(key(l)));
}

export function bodyFromPayLines(lines: PayLine[] | null | undefined): LineBody[] {
  return (lines ?? []).map((l) => ({ component: l.component, amount_minor: l.amount_minor ?? 0, percent_bp: l.percent_bp ?? 0 }));
}
