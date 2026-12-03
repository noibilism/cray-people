'use client';

import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { oneOf } from '@/lib/schemas';
import { downloadBlob, listOf, safeFileName } from '@/features/selfservice/common';
import { paySummarySchema, payslipDetailSchema, payslipSummarySchema } from './schemas';

export const usePayslips = () =>
  useQuery({
    queryKey: ['payslips', 'list'],
    queryFn: () => api.get('/me/payslips', { query: { limit: 60 }, schema: listOf(payslipSummarySchema) }),
  });

export const usePayslip = (id: string | null) =>
  useQuery({
    queryKey: ['payslips', 'detail', id],
    enabled: Boolean(id),
    queryFn: () => api.get(`/me/payslips/${id}`, { schema: oneOf(payslipDetailSchema) }),
  });

export const usePaySummary = () =>
  useQuery({
    queryKey: ['payslips', 'summary'],
    queryFn: () => api.get('/me/pay-summary', { schema: oneOf(paySummarySchema) }),
  });

export async function downloadPayslipPdf(id: string, period: string): Promise<void> {
  const blob = await api.get<Blob>(`/me/payslips/${id}/pdf`, { responseType: 'blob' });
  downloadBlob(blob, safeFileName(`payslip-${period}`, 'pdf'));
}
