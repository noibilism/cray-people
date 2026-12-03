import { z } from 'zod';

const num = z.coerce.number();

/** One leave type with the employee's balance. Aliases cover the names the backend may use. */
export const leaveBalanceSchema = z
  .object({
    type: z.string(),
    name: z.string().nullish(),
    type_name: z.string().nullish(),
    label: z.string().nullish(),
    allowed: num.nullish(),
    entitled: num.nullish(),
    taken: num.nullish(),
    pending: num.nullish(),
    balance: num.nullish(),
    remaining: num.nullish(),
    available: num.nullish(),
    carry_over: num.nullish(),
    carry_over_expires: z.string().nullish(),
    half_day_allowed: z.boolean().nullish(),
    requires_attachment: z.boolean().nullish(),
  })
  .transform((b) => {
    const allowed = b.allowed ?? b.entitled ?? 0;
    const taken = b.taken ?? 0;
    const pending = b.pending ?? 0;
    return {
      type: b.type,
      name: b.name ?? b.type_name ?? b.label ?? b.type,
      allowed,
      taken,
      pending,
      remaining: b.remaining ?? b.balance ?? b.available ?? allowed - taken - pending,
      carryOver: b.carry_over ?? 0,
      carryOverExpires: b.carry_over_expires ?? null,
      halfDayAllowed: b.half_day_allowed ?? true,
      requiresAttachment: b.requires_attachment ?? false,
    };
  });
export type LeaveBalance = z.infer<typeof leaveBalanceSchema>;

export const leaveStatusSchema = z.string();
export type LeaveStatus = string;

export const leaveRequestSchema = z
  .object({
    id: z.string(),
    type: z.string(),
    type_name: z.string().nullish(),
    start: z.string(),
    end: z.string(),
    days: num.nullish(),
    half_day: z.string().nullish(),
    reason: z.string().nullish(),
    status: leaveStatusSchema,
    approver_name: z.string().nullish(),
    decision_note: z.string().nullish(),
    employee_name: z.string().nullish(),
    employee_id: z.string().nullish(),
    created_at: z.string().nullish(),
  })
  .transform((r) => ({
    ...r,
    type_name: r.type_name ?? null,
    days: r.days ?? null,
    half_day: r.half_day && r.half_day !== 'none' ? r.half_day : null,
    reason: r.reason ?? '',
  }));
export type LeaveRequest = z.infer<typeof leaveRequestSchema>;

export const holidaySchema = z
  .object({
    id: z.string().nullish(),
    name: z.string(),
    date: z.string().nullish(),
    start: z.string().nullish(),
  })
  .transform((h) => ({
    id: h.id ?? `${h.name}-${h.date ?? h.start}`,
    name: h.name,
    date: (h.date ?? h.start ?? '').slice(0, 10),
  }));
export type Holiday = z.infer<typeof holidaySchema>;

export const teamLeaveSchema = z.object({
  id: z.string().nullish(),
  employee_id: z.string().nullish(),
  employee_name: z.string().nullish(),
  name: z.string().nullish(),
  type: z.string().nullish(),
  start: z.string(),
  end: z.string(),
  status: z.string().nullish(),
});
export type TeamLeave = z.infer<typeof teamLeaveSchema>;

export const LEAVE_STATUS: Record<
  string,
  { label: string; kind: 'good' | 'warn' | 'bad' | 'info' | 'neutral' }
> = {
  pending: { label: 'Pending approval', kind: 'warn' },
  submitted: { label: 'Pending approval', kind: 'warn' },
  approved: { label: 'Approved', kind: 'good' },
  taken: { label: 'Taken', kind: 'neutral' },
  rejected: { label: 'Rejected', kind: 'bad' },
  cancelled: { label: 'Cancelled', kind: 'neutral' },
  canceled: { label: 'Cancelled', kind: 'neutral' },
};
export const leaveStatus = (s: string) =>
  LEAVE_STATUS[s.toLowerCase()] ?? { label: s.replace(/_/g, ' '), kind: 'info' as const };

export const leaveFormSchema = z
  .object({
    type: z.string().min(1, 'Choose a leave type'),
    start: z.string().min(1, 'Pick a start date'),
    end: z.string().min(1, 'Pick an end date'),
    half_day: z.enum(['none', 'am', 'pm']),
    reason: z.string().max(500, 'Keep the note under 500 characters'),
  })
  .refine((v) => !v.start || !v.end || v.end >= v.start, {
    path: ['end'],
    message: 'End date is before the start date',
  })
  .refine((v) => v.half_day === 'none' || v.start === v.end, {
    path: ['half_day'],
    message: 'Half days apply to a single day. Set the same start and end date.',
  });
export type LeaveForm = z.infer<typeof leaveFormSchema>;
