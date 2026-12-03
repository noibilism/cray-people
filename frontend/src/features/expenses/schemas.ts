import { z } from 'zod';

const minor = z.coerce.number();

const historySchema = z
  .object({
    action: z.string().nullish(),
    status: z.string().nullish(),
    at: z.string().nullish(),
    created_at: z.string().nullish(),
    by: z.string().nullish(),
    actor: z.string().nullish(),
    actor_name: z.string().nullish(),
    note: z.string().nullish(),
    comment: z.string().nullish(),
  })
  .transform((h) => ({
    action: h.action ?? h.status ?? 'updated',
    at: h.at ?? h.created_at ?? null,
    by: h.by ?? h.actor_name ?? h.actor ?? null,
    note: h.note ?? h.comment ?? null,
  }));
export type ExpenseEvent = z.infer<typeof historySchema>;

export const expenseSchema = z
  .object({
    id: z.string(),
    category: z.string().nullish(),
    category_name: z.string().nullish(),
    amount_minor: minor,
    currency: z.string().length(3),
    date: z.string(),
    description: z.string().nullish(),
    merchant: z.string().nullish(),
    status: z.string(),
    flags: z.array(z.string()).nullish(),
    policy_message: z.string().nullish(),
    receipt_count: z.coerce.number().nullish(),
    receipts: z.array(z.unknown()).nullish(),
    reject_reason: z.string().nullish(),
    decision_note: z.string().nullish(),
    employee_name: z.string().nullish(),
    history: z.array(historySchema).nullish(),
    submitted_at: z.string().nullish(),
    paid_at: z.string().nullish(),
  })
  .transform((e) => ({
    id: e.id,
    category: e.category ?? '',
    categoryName: e.category_name ?? e.category ?? '',
    amount: e.amount_minor,
    currency: e.currency,
    date: e.date.slice(0, 10),
    description: e.description ?? '',
    merchant: e.merchant ?? null,
    status: e.status,
    flags: e.flags ?? [],
    policyMessage: e.policy_message ?? null,
    receipts: e.receipt_count ?? e.receipts?.length ?? 0,
    note: e.reject_reason ?? e.decision_note ?? null,
    employee: e.employee_name ?? null,
    history: e.history ?? [],
    submittedAt: e.submitted_at ?? null,
    paidAt: e.paid_at ?? null,
  }));
export type Expense = z.infer<typeof expenseSchema>;

const categorySchema = z
  .object({
    code: z.string().nullish(),
    key: z.string().nullish(),
    slug: z.string().nullish(),
    id: z.string().nullish(),
    name: z.string().nullish(),
    label: z.string().nullish(),
    limit_minor: minor.nullish(),
    receipt_required: z.boolean().nullish(),
  })
  .transform((c) => {
    const value = c.code ?? c.slug ?? c.key ?? c.id ?? '';
    return {
      value,
      label: c.name ?? c.label ?? value,
      limit: c.limit_minor ?? null,
      receiptRequired: c.receipt_required ?? null,
    };
  });

export const policySchema = z
  .object({
    currency: z.string().length(3).nullish(),
    categories: z.array(categorySchema).default([]),
    submit_within_days: z.coerce.number().nullish(),
    receipt_required_over_minor: minor.nullish(),
    message: z.string().nullish(),
  })
  .transform((p) => ({
    currency: p.currency ?? null,
    categories: p.categories.filter((c) => c.value),
    submitWithinDays: p.submit_within_days ?? 30,
    receiptOver: p.receipt_required_over_minor ?? null,
    message: p.message ?? null,
  }));
export type ExpensePolicy = z.infer<typeof policySchema>;

export const FALLBACK_CATEGORIES = [
  { value: 'travel', label: 'Travel and lodging', limit: null, receiptRequired: null },
  { value: 'meals', label: 'Meals and entertainment', limit: null, receiptRequired: null },
  { value: 'software', label: 'Software and subscriptions', limit: null, receiptRequired: null },
  { value: 'communication', label: 'Phone and data', limit: null, receiptRequired: null },
  { value: 'other', label: 'Other', limit: null, receiptRequired: null },
];

export const EXPENSE_STATUS: Record<
  string,
  { label: string; kind: 'good' | 'warn' | 'bad' | 'info' | 'neutral' }
> = {
  draft: { label: 'Draft', kind: 'neutral' },
  submitted: { label: 'Submitted', kind: 'warn' },
  pending: { label: 'Pending approval', kind: 'warn' },
  pending_manager: { label: 'Pending manager', kind: 'warn' },
  pending_finance: { label: 'Pending finance', kind: 'info' },
  approved: { label: 'Approved', kind: 'good' },
  rejected: { label: 'Rejected', kind: 'bad' },
  withdrawn: { label: 'Withdrawn', kind: 'neutral' },
  paid: { label: 'Paid', kind: 'good' },
  info_requested: { label: 'More info needed', kind: 'warn' },
};
export const expenseStatus = (s: string) =>
  EXPENSE_STATUS[s.toLowerCase()] ?? {
    label: s.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase()),
    kind: 'info' as const,
  };

export const OPEN_STATUSES = ['submitted', 'pending', 'pending_manager', 'pending_finance', 'info_requested'];

export const RECEIPT_TYPES = ['image/jpeg', 'image/png', 'image/webp', 'image/heic', 'application/pdf'];
export const RECEIPT_EXT = ['.jpg', '.jpeg', '.png', '.webp', '.heic', '.pdf'];
export const RECEIPT_MAX = 10 * 1024 * 1024;

export const expenseFormSchema = z.object({
  category: z.string().min(1, 'Choose a category'),
  amount: z.string().min(1, 'Enter the amount'),
  currency: z.string().length(3, 'Choose a currency'),
  date: z
    .string()
    .min(1, 'Enter the date on the receipt')
    .refine((v) => v <= new Date().toISOString().slice(0, 10), 'The date cannot be in the future'),
  description: z
    .string()
    .trim()
    .min(2, 'Add a short business reason')
    .max(500, 'Keep it under 500 characters'),
  merchant: z.string().max(120).optional(),
});
export type ExpenseForm = z.infer<typeof expenseFormSchema>;
