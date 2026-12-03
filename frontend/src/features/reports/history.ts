'use client';

import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { listOf } from '@/features/ops/http';
import { moneyish } from '@/features/ops/money';

const entityish = z
  .union([z.string(), z.object({ id: z.string().nullish(), name: z.string().nullish() })])
  .nullish();
export const entityName = (e: z.infer<typeof entityish>): string =>
  typeof e === 'string' ? e : (e?.name ?? '');

export const payrollRunSchema = z.object({
  id: z.string(),
  period: z.string().nullish(),
  entity: entityish,
  entity_name: z.string().nullish(),
  people: z.number().nullish(),
  headcount: z.number().nullish(),
  employee_count: z.number().nullish(),
  currency: z.string().nullish(),
  gross: moneyish,
  gross_pay: moneyish,
  deductions: moneyish,
  total_deductions: moneyish,
  net: moneyish,
  net_pay: moneyish,
  employer_cost: moneyish,
  status: z.string().default('draft'),
  approved_by: z.string().nullish(),
  pay_date: z.string().nullish(),
  paid_at: z.string().nullish(),
});
export type PayrollRun = z.infer<typeof payrollRunSchema>;

export const runStatusLabels = {
  draft: { label: 'Draft', kind: 'neutral' },
  calculated: { label: 'Calculated', kind: 'info' },
  submitted: { label: 'Awaiting approval', kind: 'warn' },
  pending_approval: { label: 'Awaiting approval', kind: 'warn' },
  approved: { label: 'Approved', kind: 'info' },
  paid: { label: 'Paid', kind: 'good' },
  rejected: { label: 'Rejected', kind: 'bad' },
  reversed: { label: 'Reversed', kind: 'bad' },
  reversed_in_part: { label: 'Reversed in part', kind: 'warn' },
} as const;

export const FILE_KINDS = [
  { kind: 'bank', label: 'Bank payment file', hint: 'NIBSS and ACH formats' },
  { kind: 'payslips', label: 'Payslips, all employees', hint: 'Password-protected PDF bundle' },
  { kind: 'paye', label: 'PAYE schedule', hint: 'Per authority, ready to file' },
  { kind: 'pension', label: 'Pension schedule', hint: 'Employee and employer' },
  { kind: 'nhf', label: 'NHF and other statutory', hint: 'Per authority' },
  { kind: 'journal', label: 'Journal for the ledger', hint: 'Posting format' },
] as const;

export function usePayrollRuns(p: { entity: string; year: string; status: string }) {
  return useQuery({
    queryKey: ['payroll-history', p],
    queryFn: () =>
      api.get('/admin/payroll/runs', {
        query: {
          entity: p.entity || undefined,
          year: p.year || undefined,
          status: p.status || undefined,
          limit: 100,
        },
        schema: listOf(payrollRunSchema),
      }),
  });
}

// ---- expenses ----
export const claimSchema = z.object({
  id: z.string(),
  number: z.string().nullish(),
  reference: z.string().nullish(),
  date: z.string().nullish(),
  submitted_at: z.string().nullish(),
  employee: z.string().nullish(),
  employee_name: z.string().nullish(),
  entity: entityish,
  category: z.string().nullish(),
  description: z.string().nullish(),
  merchant: z.string().nullish(),
  amount: moneyish,
  currency: z.string().nullish(),
  status: z.string().default('submitted'),
  approver: z.string().nullish(),
  flagged: z.boolean().nullish(),
});
export type Claim = z.infer<typeof claimSchema>;

export const claimStatusMap = {
  draft: { label: 'Draft', kind: 'neutral' },
  submitted: { label: 'Awaiting approval', kind: 'warn' },
  pending: { label: 'Awaiting approval', kind: 'warn' },
  awaiting_approval: { label: 'Awaiting approval', kind: 'warn' },
  approved: { label: 'Approved', kind: 'info' },
  paid: { label: 'Paid', kind: 'good' },
  rejected: { label: 'Rejected', kind: 'bad' },
  flagged: { label: 'Flagged', kind: 'bad' },
  info_requested: { label: 'Info requested', kind: 'warn' },
} as const;

export const expenseStatsSchema = z.object({
  currency: z.string().nullish(),
  total_claims: z.number().nullish(),
  claims_this_month: z.number().nullish(),
  paid_total: moneyish,
  avg_claim: moneyish,
  avg_approval_days: z.number().nullish(),
  sla_days: z.number().nullish(),
  flagged: z.number().nullish(),
  flagged_pct: z.number().nullish(),
  by_category: z
    .array(z.object({ category: z.string(), amount: z.number() }))
    .nullish()
    .transform((v) => v ?? []),
  by_month: z
    .array(z.object({ month: z.string(), amount: z.number() }))
    .nullish()
    .transform((v) => v ?? []),
});
export type ExpenseStats = z.infer<typeof expenseStatsSchema>;

export interface ClaimFilters {
  q: string;
  entity: string;
  category: string;
  status: string;
  months: string;
}
function fromDate(months: string): string | undefined {
  if (!months) return undefined;
  const d = new Date();
  if (months === 'ytd') return `${d.getUTCFullYear()}-01-01`;
  d.setUTCMonth(d.getUTCMonth() - Number(months));
  return d.toISOString().slice(0, 10);
}
export function useClaims(f: ClaimFilters, page: number) {
  return useQuery({
    queryKey: ['expense-history', f, page],
    placeholderData: (p) => p,
    queryFn: () =>
      api.get('/admin/expenses/history', {
        query: {
          q: f.q || undefined,
          entity: f.entity || undefined,
          category: f.category || undefined,
          status: f.status || undefined,
          from: fromDate(f.months),
          page,
          limit: 25,
        },
        schema: listOf(claimSchema),
      }),
  });
}
export function useExpenseStats(f: Pick<ClaimFilters, 'entity' | 'months'>) {
  return useQuery({
    queryKey: ['expense-stats', f],
    queryFn: () =>
      api.get('/admin/expenses/stats', {
        query: { entity: f.entity || undefined, from: fromDate(f.months) },
        schema: oneOf(expenseStatsSchema),
      }),
  });
}
