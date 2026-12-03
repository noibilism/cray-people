'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { listOf, newKey } from '@/features/selfservice/common';
import {
  holidaySchema,
  leaveBalanceSchema,
  leaveRequestSchema,
  teamLeaveSchema,
  type LeaveForm,
} from './schemas';

export const timeoffKeys = {
  balances: ['timeoff', 'balances'] as const,
  requests: ['timeoff', 'requests'] as const,
  holidays: (year: number) => ['timeoff', 'holidays', year] as const,
  calendar: (from: string, to: string) => ['timeoff', 'calendar', from, to] as const,
  team: ['timeoff', 'team-requests'] as const,
};

export const useLeaveBalances = () =>
  useQuery({
    queryKey: timeoffKeys.balances,
    queryFn: () => api.get('/me/leave/balances', { schema: listOf(leaveBalanceSchema) }),
  });

export const useLeaveRequests = () =>
  useQuery({
    queryKey: timeoffKeys.requests,
    queryFn: () =>
      api.get('/me/leave/requests', { query: { limit: 100 }, schema: listOf(leaveRequestSchema) }),
  });

export const useHolidays = (year: number) =>
  useQuery({
    queryKey: timeoffKeys.holidays(year),
    queryFn: () => api.get('/holidays', { query: { year }, schema: listOf(holidaySchema) }),
    staleTime: 10 * 60_000,
  });

export const useTeamCalendar = (from: string, to: string) =>
  useQuery({
    queryKey: timeoffKeys.calendar(from, to),
    queryFn: () => api.get('/calendar/team', { query: { from, to }, schema: listOf(teamLeaveSchema) }),
  });

export const useTeamRequests = (enabled: boolean) =>
  useQuery({
    queryKey: timeoffKeys.team,
    enabled,
    queryFn: () =>
      api.get('/team/leave/requests', { query: { status: 'pending' }, schema: listOf(leaveRequestSchema) }),
  });

const created = z.object({ id: z.string() }).or(z.object({ data: z.object({ id: z.string() }) }));

export function useCreateLeave() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ form, file }: { form: LeaveForm; file: File | null }) => {
      const body: Record<string, unknown> = {
        type: form.type,
        start: form.start,
        end: form.end,
        reason: form.reason,
      };
      if (form.half_day !== 'none') body.half_day = form.half_day;
      const res = await api.post('/me/leave/requests', body, { idempotencyKey: newKey() });
      let attachmentFailed = false;
      if (file) {
        const parsed = created.safeParse(res);
        const id = parsed.success ? ('id' in parsed.data ? parsed.data.id : parsed.data.data.id) : null;
        if (id) {
          const fd = new FormData();
          fd.append('file', file);
          try {
            await api.post(`/me/leave/requests/${id}/attachments`, undefined, { formData: fd });
          } catch {
            attachmentFailed = true;
          }
        } else attachmentFailed = true;
      }
      return { attachmentFailed };
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['timeoff'] });
    },
  });
}

export function useCancelLeave() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      api.post(`/me/leave/requests/${id}/cancel`, undefined, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['timeoff'] }),
  });
}

export function useDecideLeave() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, action, reason }: { id: string; action: 'approve' | 'reject'; reason?: string }) =>
      api.post(`/team/leave/requests/${id}/${action}`, reason ? { reason } : undefined, {
        idempotencyKey: newKey(),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['timeoff'] }),
  });
}
