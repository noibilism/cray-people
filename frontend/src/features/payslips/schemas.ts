import { z } from 'zod';

const minor = z.coerce.number();

const lineSchema = z
  .object({
    code: z.string().nullish(),
    label: z.string().nullish(),
    name: z.string().nullish(),
    amount_minor: minor.nullish(),
    amount: minor.nullish(),
    kind: z.string().nullish(),
  })
  .transform((l) => ({
    code: l.code ?? '',
    label: l.label ?? l.name ?? l.code ?? 'Item',
    amount: l.amount_minor ?? l.amount ?? 0,
  }));
export type PayLine = z.infer<typeof lineSchema>;

export const payslipSummarySchema = z
  .object({
    id: z.string(),
    employee_id: z.string().nullish(),
    period: z.string(),
    pay_date: z.string().nullish(),
    status: z.string().nullish(),
    locked: z.boolean().nullish(),
    currency: z.string().length(3),
    net_minor: minor.nullish(),
    net: minor.nullish(),
    gross_minor: minor.nullish(),
  })
  .transform((p) => ({
    id: p.id,
    employee_id: p.employee_id ?? null,
    period: p.period,
    pay_date: p.pay_date ?? null,
    status: p.status ?? null,
    locked:
      p.locked ?? ['locked', 'scheduled', 'pending', 'processing'].includes((p.status ?? '').toLowerCase()),
    currency: p.currency,
    net: p.net_minor ?? p.net ?? null,
    gross: p.gross_minor ?? null,
  }));
export type PayslipSummary = z.infer<typeof payslipSummarySchema>;

export const payslipDetailSchema = z
  .object({
    id: z.string(),
    employee_name: z.string().nullish(),
    employee_number: z.string().nullish(),
    entity_name: z.string().nullish(),
    period: z.string(),
    pay_date: z.string().nullish(),
    status: z.string().nullish(),
    currency: z.string().length(3),
    earnings: z.array(lineSchema).default([]),
    deductions: z.array(lineSchema).default([]),
    employer_contributions: z.array(lineSchema).default([]),
    gross_minor: minor,
    net_minor: minor,
    tax_minor: minor.nullish(),
    paye_minor: minor.nullish(),
    pension_minor: minor.nullish(),
    pension_employee_minor: minor.nullish(),
    total_deductions_minor: minor.nullish(),
    bank_account: z.string().nullish(),
    bank_name: z.string().nullish(),
  })
  .transform((p) => {
    const find = (re: RegExp) =>
      p.deductions.find((d) => re.test(`${d.code} ${d.label}`.toLowerCase()))?.amount;
    return {
      id: p.id,
      employee_name: p.employee_name ?? null,
      employee_number: p.employee_number ?? null,
      entity_name: p.entity_name ?? null,
      period: p.period,
      pay_date: p.pay_date ?? null,
      status: p.status ?? null,
      currency: p.currency,
      earnings: p.earnings,
      deductions: p.deductions,
      employer: p.employer_contributions,
      gross: p.gross_minor,
      net: p.net_minor,
      tax: p.tax_minor ?? p.paye_minor ?? find(/paye|tax/) ?? 0,
      pension: p.pension_employee_minor ?? p.pension_minor ?? find(/pension/) ?? 0,
      totalDeductions: p.total_deductions_minor ?? p.deductions.reduce((s, d) => s + d.amount, 0),
      bank: p.bank_account ?? null,
      bankName: p.bank_name ?? null,
    };
  });
export type PayslipDetail = z.infer<typeof payslipDetailSchema>;

export const paySummarySchema = z
  .object({
    year: z.coerce.number().nullish(),
    currency: z.string().length(3),
    gross_minor: minor.nullish(),
    tax_minor: minor.nullish(),
    pension_minor: minor.nullish(),
    net_minor: minor.nullish(),
    ytd: z
      .object({
        gross_minor: minor.nullish(),
        tax_minor: minor.nullish(),
        pension_minor: minor.nullish(),
        net_minor: minor.nullish(),
      })
      .nullish(),
  })
  .transform((s) => ({
    year: s.year ?? new Date().getUTCFullYear(),
    currency: s.currency,
    gross: s.ytd?.gross_minor ?? s.gross_minor ?? 0,
    tax: s.ytd?.tax_minor ?? s.tax_minor ?? 0,
    pension: s.ytd?.pension_minor ?? s.pension_minor ?? 0,
    net: s.ytd?.net_minor ?? s.net_minor ?? 0,
  }));
export type PaySummary = z.infer<typeof paySummarySchema>;
