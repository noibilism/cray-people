import { z } from 'zod';
import { oneOf } from '@/lib/schemas';
import { listOf, statusKey, titleCase } from '@/features/workflow/util';
import type { ChipKind } from '@/components/ui/Chip';

const n = z.number().nullish();
const s = z.string().nullish();

export const expenseSchema = z.object({
  id: z.string(),
  employee_name: z.string(),
  department: s,
  department_path: s,
  entity_name: s,
  category: s,
  category_name: s,
  merchant: s,
  description: s,
  amount_minor: z.number(),
  currency: s,
  date: s,
  submitted_at: s,
  status: z.string(),
  flags: z.array(z.string()).nullish(),
  receipts_count: n,
});
export type AdminExpense = z.infer<typeof expenseSchema>;
export const expenseList = listOf(expenseSchema);

export const statsSchema = z.object({
  currency: s,
  by_category: z
    .array(z.object({ category: z.string(), name: s, total_minor: z.number(), count: n }))
    .nullish(),
  by_month: z.array(z.object({ month: z.string(), total_minor: z.number() })).nullish(),
  summary: z
    .object({
      pending_count: n,
      pending_minor: n,
      flagged_count: n,
      approved_unpaid_minor: n,
      paid_month_minor: n,
      paid_month_count: n,
    })
    .nullish(),
});
export type ExpenseStats = z.infer<typeof statsSchema>;
export const statsResponse = oneOf(statsSchema);

export const policySchema = z.object({
  currency: s,
  receipt_required_above_minor: n,
  submission_window_days: n,
  limits: z
    .array(
      z.object({
        category: z.string(),
        category_name: s,
        per_claim_minor: n,
        per_month_minor: n,
      }),
    )
    .nullish(),
});
export type ExpensePolicy = z.infer<typeof policySchema>;
export const policyResponse = oneOf(policySchema);

export const categorySchema = z.object({
  id: z.string(),
  code: s,
  name: z.string(),
  gl_code: s,
  active: z.boolean().nullish(),
});
export type ExpenseCategory = z.infer<typeof categorySchema>;
export const categoryList = listOf(categorySchema);

const CLOSED = [
  'approved',
  'paid',
  'rejected',
  'info_requested',
  'returned',
  'draft',
  'withdrawn',
  'cancelled',
];

export function expenseStatus(raw: string): {
  key: string;
  label: string;
  kind: ChipKind;
  actionable: boolean;
} {
  const k0 = statusKey(raw);
  const k = k0 === 'finance_approved' ? 'approved' : k0;
  const actionable = !CLOSED.includes(k);
  if (k === 'approved') return { key: k, label: 'Approved', kind: 'good', actionable };
  if (k === 'paid') return { key: k, label: 'Paid', kind: 'info', actionable };
  if (k === 'rejected') return { key: k, label: 'Rejected', kind: 'bad', actionable };
  if (k === 'info_requested' || k === 'returned')
    return { key: k, label: 'Info requested', kind: 'warn', actionable };
  if (k === 'draft') return { key: k, label: 'Draft', kind: 'neutral', actionable };
  if (k === 'withdrawn' || k === 'cancelled')
    return { key: k, label: 'Withdrawn', kind: 'neutral', actionable };
  return { key: k, label: 'Awaiting approval', kind: 'warn', actionable };
}

export const FLAG_LABELS: Record<string, string> = {
  duplicate: 'Duplicate',
  over_limit: 'Over limit',
  no_receipt: 'No receipt',
  alcohol: 'Alcohol on bill',
  weekend: 'Weekend spend',
};
export const flagLabel = (f: string) => FLAG_LABELS[f] ?? titleCase(f);
