import { z } from 'zod';
import { oneOf } from '@/lib/schemas';
import { listOf, statusKey, titleCase } from '@/features/workflow/util';
import type { ChipKind } from '@/components/ui/Chip';
import { formatDate } from '@/lib/format';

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

export const runEventSchema = z.object({
  id: s,
  action: z.string(),
  actor_name: s,
  note: s,
  created_at: s,
});
export type RunEvent = z.infer<typeof runEventSchema>;

/** A bank account as the exceptions show it. Numbers are always masked by the API. */
export const exAccountSchema = z.object({
  bank_name: s,
  account_masked: s,
  effective_from: s,
});
export type ExAccount = z.infer<typeof exAccountSchema>;

export const bankExceptionSchema = z.object({
  employee_id: z.string(),
  employee_name: z.string(),
  employee_number: s,
  code: z.string(),
  severity: s,
  message: s,
  excluded_from_payment: z.boolean().nullish(),
  net_minor: n,
  currency: s,
  paying_account: exAccountSchema.nullish(),
  pending_account: exAccountSchema.nullish(),
  acknowledged: z.boolean().nullish(),
  acknowledged_by: s,
  acknowledged_at: s,
});
export type BankException = z.infer<typeof bankExceptionSchema>;

export const exceptionSummarySchema = z.object({
  count: z.number().nullish(),
  unacknowledged: z.number().nullish(),
  excluded_count: z.number().nullish(),
  excluded_net_minor: z.number().nullish(),
  requires_acknowledgement: z.boolean().nullish(),
});
export type ExceptionSummary = z.infer<typeof exceptionSummarySchema>;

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
  payout_status: s,
  inputs: z.array(runInputSchema).nullish(),
  events: z.array(runEventSchema).nullish(),
  exceptions: z.array(bankExceptionSchema).nullish(),
  exception_summary: exceptionSummarySchema.nullish(),
});
export type PayrollRun = z.infer<typeof runSchema>;
export const runResponse = oneOf(runSchema);
export const runList = listOf(runSchema);

export const lineSchema = z.object({
  id: z.string(),
  employee_id: s,
  employee_name: z.string(),
  department: s,
  department_path: s,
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
  bank_status: s,
  excluded_from_payment: z.boolean().nullish(),
  bank_pending_from: s,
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
  department_path: s,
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

// ---------- Payroll bank hold ----------

export interface ExceptionMeta {
  label: string;
  kind: ChipKind;
  /** Blocks payment (line left out) as opposed to a warning (a previous account is paid). */
  blocks: boolean;
}

/** Severity badge per exception code. Blocking codes read as "bad", warnings as "warn". */
export function exceptionMeta(code: string, severity?: string | null): ExceptionMeta {
  const blocks = severity
    ? severity === 'blocks_payment'
    : code === 'bank_on_hold' || code === 'bank_missing';
  switch (code) {
    case 'bank_on_hold':
      return { label: 'Not paid: bank on hold', kind: 'bad', blocks };
    case 'bank_missing':
      return { label: 'Not paid: no bank', kind: 'bad', blocks };
    case 'bank_change_pending':
      return { label: 'Bank change pending', kind: 'warn', blocks };
    case 'bank_changed_after_calculation':
      return { label: 'Bank changed after calculation', kind: 'warn', blocks };
    default:
      return { label: titleCase(code || 'exception'), kind: blocks ? 'bad' : 'warn', blocks };
  }
}

/** Column text and chip colour for a payroll line's bank_status. */
export function bankStatusMeta(l: {
  bank_status?: string | null;
  excluded_from_payment?: boolean | null;
  bank_pending_from?: string | null;
}): { label: string; kind: ChipKind } {
  const st = statusKey(l.bank_status);
  if (st === 'prior_in_use')
    return {
      label: l.bank_pending_from
        ? `Previous account in use until ${formatDate(l.bank_pending_from)}`
        : 'Previous account in use',
      kind: 'warn',
    };
  if (st === 'on_hold') return { label: 'On hold, not paid', kind: 'bad' };
  if (st === 'missing') return { label: 'No bank', kind: 'bad' };
  if (l.excluded_from_payment) return { label: 'Not paid', kind: 'bad' };
  return { label: 'Ok', kind: 'good' };
}

/** Run events the timeline knows by name. Anything else is title cased. */
export const EVENT_LABELS: Record<string, string> = {
  created: 'Run created',
  input_added: 'Input added',
  input_removed: 'Input removed',
  calculated: 'Calculated',
  submitted: 'Sent for approval',
  approved: 'Approved',
  rejected: 'Rejected',
  paid: 'Paid',
  reversed: 'Reversed',
  payment_failed: 'Some payments failed',
  exceptions_acknowledged: 'Bank exceptions acknowledged',
  payment_held: 'Lines held, not paid',
};

export function eventLabel(action: string): string {
  return EVENT_LABELS[action] ?? titleCase(action);
}

export function eventKind(action: string): ChipKind {
  if (action === 'payment_held' || action === 'exceptions_acknowledged' || action === 'payment_failed')
    return action === 'exceptions_acknowledged' ? 'info' : 'warn';
  if (action === 'rejected' || action === 'reversed') return 'bad';
  if (action === 'approved' || action === 'paid') return 'good';
  return 'neutral';
}

/** The run is approved, some lines were paid and the held ones wait for their account to take effect. */
export function hasHeldLines(run: PayrollRun): boolean {
  return (
    runStatus(run.status).key === 'approved' &&
    run.payout_status === 'partial' &&
    (run.events ?? []).some((e) => e.action === 'payment_held')
  );
}

/** One part of pay: an earning (basic, housing, transport) or a deduction (cooperative, union dues). */
export const payComponentSchema = z.object({
  id: z.string(),
  entity_id: s,
  entity_name: s,
  code: z.string(),
  name: z.string(),
  kind: z.enum(['earning', 'deduction']),
  calc: z.enum(['fixed', 'percent_basic', 'percent_gross']),
  default_minor: n,
  default_bp: n,
  is_basic: z.boolean(),
  taxable: z.boolean(),
  pensionable: z.boolean(),
  pre_tax: z.boolean(),
  prorate: z.boolean(),
  sort_order: n,
  status: s,
});
export type PayComponent = z.infer<typeof payComponentSchema>;
export const payComponentResponse = oneOf(payComponentSchema);
export const payComponentList = z.union([
  z.object({ data: z.array(payComponentSchema) }).transform((x) => x.data),
  z.array(payComponentSchema),
]);

/** One line of a pay structure or an employee's pay: a component and its amount or percentage. */
export const payLineSchema = z.object({
  component: z.string(),
  code: s,
  name: s,
  kind: s,
  calc: s,
  is_basic: z.boolean().nullish(),
  amount_minor: n,
  percent_bp: n,
  computed_minor: n,
  status: s,
});
export type PayLine = z.infer<typeof payLineSchema>;

export const profileSchema = z.object({
  id: z.string(),
  employee_id: z.string(),
  employee_name: s,
  employee_number: s,
  entity_id: s,
  entity_name: s,
  pay_group_name: s,
  currency: s,
  bank_name: s,
  account_name: s,
  bank_account: s,
  bank_on_hold: z.boolean().nullish(),
  bank_effective_from: s,
  pending_bank: exAccountSchema.nullish(),
  status: s,
  gross_minor: n,
  lines: z.array(payLineSchema).nullish(),
  pay_source: s,
  scale_id: s,
  /** Per employee pension override: rates in basis points, or an opt out. Null rates mean the country default. */
  pension: z
    .object({ employee_bp: n, employer_bp: n, opt_out: z.boolean().nullish() })
    .nullish(),
});
export type PayProfile = z.infer<typeof profileSchema>;
export const profileResponse = oneOf(profileSchema);

/** What a level earns: everywhere (department null) or in one department and the ones below it. */
export const payScaleSchema = z.object({
  id: z.string(),
  grade_id: z.string(),
  grade_code: s,
  grade_name: s,
  grade_level: n,
  department_id: s,
  department_name: s,
  scope: s,
  currency: z.string(),
  gross_minor: z.number(),
  structure: s,
  structure_name: s,
  status: s,
  lines: z.array(payLineSchema).nullish(),
});
export type PayScale = z.infer<typeof payScaleSchema>;
export const payScaleResponse = oneOf(payScaleSchema);
export const payScaleList = z.union([
  z.object({ data: z.array(payScaleSchema) }).transform((x) => x.data),
  z.array(payScaleSchema),
]);

export const resolveSchema = z.object({
  found: z.boolean(),
  reason: s,
  currency: s,
  gross_minor: n,
  scale: payScaleSchema.nullish(),
});
export type ResolvedPay = z.infer<typeof resolveSchema>;
export const resolveResponse = oneOf(resolveSchema);
export const profileList = listOf(profileSchema);
