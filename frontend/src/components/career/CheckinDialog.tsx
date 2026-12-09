'use client';

import { ConfirmDialog } from '@/components/employee/selfservice/Dialogs';
import type { CheckinViewer } from '@/features/career/schemas';

export interface CheckinDialogProps {
  open: boolean;
  viewer: CheckinViewer;
  periodLabel: string;
  loading: boolean;
  onConfirm: () => void;
  onClose: () => void;
}

const COPY: Record<CheckinViewer, { title: string; message: string; label: string }> = {
  employee: {
    title: 'Confirm this quarter?',
    message:
      'You are saying you reviewed your plan goals with your manager this quarter. This is final once confirmed and you cannot undo it.',
    label: 'Confirm this quarter',
  },
  manager: {
    title: 'Confirm this quarter?',
    message:
      'You are saying you reviewed the plan goals with the employee this quarter. This is final once confirmed. It changes no pay or title.',
    label: 'Confirm this quarter',
  },
  hr: {
    title: 'Record this check-in?',
    message: 'This records that the discussion happened. It changes nothing else, and it is final once confirmed.',
    label: 'HR confirm',
  },
};

/** The short "what does confirming mean" dialog. Loaded on first use. */
export default function CheckinDialog({ open, viewer, periodLabel, loading, onConfirm, onClose }: CheckinDialogProps) {
  const c = COPY[viewer];
  return (
    <ConfirmDialog
      open={open}
      title={`${c.title.replace('?', '')} for ${periodLabel}?`}
      message={<p data-testid="checkin-confirm-copy">{c.message}</p>}
      confirmLabel={c.label}
      loading={loading}
      onClose={onClose}
      onConfirm={onConfirm}
    />
  );
}
