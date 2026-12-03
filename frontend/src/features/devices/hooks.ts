'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { listOf, newKey } from '@/features/selfservice/common';
import { deviceSchema, type IssueForm } from './schemas';

export const useDevices = () =>
  useQuery({
    queryKey: ['devices', 'mine'],
    queryFn: () => api.get('/me/devices', { schema: listOf(deviceSchema) }),
  });

export function useAcknowledgeDevice() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      api.post(`/me/devices/${id}/acknowledge`, undefined, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['devices'] }),
  });
}

export function useReportIssue() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, form }: { id: string; form: IssueForm }) =>
      api.post(`/me/devices/${id}/report-issue`, form, { idempotencyKey: newKey() }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['devices'] }),
  });
}
