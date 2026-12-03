import { z } from 'zod';
import { oneOf } from '@/lib/schemas';
import { listOf, statusKey, titleCase } from '@/features/workflow/util';
import type { ChipKind } from '@/components/ui/Chip';

const n = z.number().nullish();
const s = z.string().nullish();

export const runInputSchema = z.object({
  id: s,
  employee_id: s,
  employee_name: s,
  kind: s,
  label: s,
  amount_minor: n,
});
export type RunInput = z.infer<typeof runInputSchema>;

export const runSchema = z.object({
  id: z.string(),
  entity: s,
  entity_name: s,
  period: z.string(),
  pay_group: s,
  pay_group_name: s,
  status: z.string(),
  currency: s,
  created_by: s,
  created_by_name: s,
  created_at: s,
  pay_date: s,
  employee_count: n,
  total_gross_minor: n,
  total_net_minor: n,
  total_deductions_minor: n,
  employer_cost_minor: n,
  provider: s,
  mock: z.boolean().nullish(),
  reject_reason: s,
  rejected_by_name: s,
  approved_by_name: s,
  approved_at: s,
  paid_at: s,
  reversed_at: s,
  flagged_count: n,
  inputs: z.array(runInputSchema).nullish(),
});
export type PayrollRun = z.infer<typeof runSchema>;
export const runResponse = oneOf(runSchema);
export const runList = listOf(runSchema);

export const lineSchema = z.object({
  id: z.string(),
  employee_id: s,
  employee_name: z.string(),
  department: s,
  basic_minor: n,
  allowances_minor: n,
  bonus_minor: n,
  gross_minor: n,
  tax_minor: n,
  pension_employee_minor: n,
  pension_employer_minor: n,
  statutory_other_minor: n,
  nhf_minor: n,
  loans_minor: n,
  other_deductions_minor: n,
  net_minor: n,
  employer_cost_minor: n,
  change_note: s,
});
export type RunLine = z.infer<typeof lineSchema>;
export const lineList = listOf(lineSchema);

export const varianceSchema = z.object({
  employee_id: s,
  employee_name: z.string(),
  previous_net_minor: n,
  net_minor: n,
  delta_minor: n,
  delta_pct: n,
  reason: s,
});
export type VarianceRow = z.infer<typeof varianceSchema>;
export const varianceList = z.preprocess(
  (v) => (Array.isArray(v) ? { data: v } : v),
  z.object({ data: z.array(varianceSchema), summary: z.object({ flagged: n, threshold_pct: n }).nullish() }),
);

export const configItemSchema = z.object({ id: z.string() }).catchall(z.unknown());
export type ConfigItem = z.infer<typeof configItemSchema>;
export const configList = listOf(configItemSchema);

export const statutorySchema = z.object({
  code: s,
  name: z.string(),
  country: s,
  employee_rate: n,
  employer_rate: n,
  cap_minor: n,
  currency: s,
  due_day: s,
  description: s,
});
export type StatutoryItem = z.infer<typeof statutorySchema>;
export const statutoryResponse = z.preprocess(
  (v) => (Array.isArray(v) ? { data: v } : v),
  z.object({ data: z.array(statutorySchema) }),
);

export const personSchema = z.object({
  id: z.string(),
  name: s,
  first_name: s,
  last_name: s,
  email: s,
  department: s,
});
export const peopleList = listOf(personSchema);

export const entitySchema = z.object({ id: z.string(), name: z.string(), currency: s, default_currency: s });
export const entityList = listOf(entitySchema);

export const RUN_STEPS = ['Inputs', 'Calculate', 'Review', 'Approve', 'Pay', 'File'] as const;

export interface RunStatusMeta {
  key: string;
  label: string;
  kind: ChipKind;
  step: number;
}

/** Map backend status text (several spellings tolerated) to a label, chip colour and stepper position. */
export function runStatus(raw: string): RunStatusMeta {
  const k = statusKey(raw);
  switch (k) {
    case 'draft':
      return { key: 'draft', label: 'Draft', kind: 'neutral', step: 0 };
    case 'calculated':
    case 'review':
    case 'in_review':
      return { key: 'calculated', label: 'Calculated', kind: 'info', step: 2 };
    case 'pending_approval':
    case 'submitted':
    case 'awaiting_approval':
      return { key: 'pending_approval', label: 'Pending approval', kind: 'warn', step: 3 };
    case 'approved':
      return { key: 'approved', label: 'Approved', kind: 'good', step: 4 };
    case 'rejected':
      return { key: 'rejected', label: 'Rejected', kind: 'bad', step: 1 };
    case 'paid':
    case 'filed':
      return { key: 'paid', label: 'Paid', kind: 'good', step: 5 };
    case 'reversed':
      return { key: 'reversed', label: 'Reversed', kind: 'bad', step: 5 };
    default:
      return { key: k, label: titleCase(k || 'unknown'), kind: 'neutral', step: 0 };
  }
}

export const FILE_KINDS = [
  { key: 'bank', label: 'Bank file', ext: 'csv' },
  { key: 'payslips', label: 'Payslips', ext: 'zip' },
  { key: 'paye', label: 'PAYE schedule', ext: 'csv' },
  { key: 'pension', label: 'Pension schedule', ext: 'csv' },
  { key: 'nhf', label: 'NHF schedule', ext: 'csv' },
  { key: 'journal', label: 'Journal', ext: 'csv' },
] as const;
export type FileKind = (typeof FILE_KINDS)[number]['key'];

/** Variance above this share of last month's net needs an explanation. */
export const VARIANCE_FLAG_PCT = 10;

export function periodLabel(period: string): string {
  const m = /^(\d{4,})-(\d{2})$/.exec(period);
  if (!m) return period;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, 1));
  if (Number.isNaN(d.getTime())) return period;
  return new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(d);
}
