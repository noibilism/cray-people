'use client';

import { useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useToast } from '@/components/ui';
import { putEmployeePay, useEmployeePay, useResolvedPay, payrollKeys } from '@/features/admin-payroll/hooks';
import { useAddHistoryNote } from '@/features/people/hooks';
import type { PersonDetail } from '@/features/people/schemas';
import { useSession } from '@/lib/auth/context';
import { formatMoney } from '@/lib/format';

/**
 * Shown in the Promote and Transfer dialogs when the new level or department has a pay structure that differs from
 * the employee's pay. It only suggests: pay never changes unless HR ticks the confirmation, and then a note about
 * it is added to the employee history (which is audited). The structure can only be applied here when the change is
 * effective today or earlier and the entity stays the same; otherwise the notice points to the Pay tab.
 */
export function usePayChangeNotice({
  person,
  grade,
  department,
  entity,
  effective,
  open,
  action,
}: {
  person: PersonDetail;
  grade: string;
  department: string;
  entity: string;
  effective: string;
  open: boolean;
  action: 'promotion' | 'transfer';
}) {
  const { can, canAny } = useSession();
  const canRead = canAny(['payroll:run', 'payroll:read']);
  const canApply = can('payroll:run');
  const toast = useToast();
  const qc = useQueryClient();
  const addNote = useAddHistoryNote(person.id);
  const [confirmed, setConfirmed] = useState(false);
  const wasOpen = useRef(open);
  if (wasOpen.current !== open) {
    wasOpen.current = open;
    if (confirmed) setConfirmed(false);
  }

  const newGrade = grade || person.grade_id || '';
  const newDept = department || person.department_id || '';
  const changed = newGrade !== (person.grade_id ?? '') || newDept !== (person.department_id ?? '');
  const entityChanged = Boolean(entity) && entity !== (person.entity_id ?? '');
  const profile = useEmployeePay(person.id, open && canRead && changed);
  const resolved = useResolvedPay(
    { entity_id: entity || person.entity_id || '', grade_id: newGrade, department_id: newDept },
    open && canRead && changed && Boolean(newGrade),
  );
  const pf = profile.data ?? null;
  const scale = resolved.data?.found ? (resolved.data.scale ?? null) : null;
  const differs = open && changed && pf !== null && scale !== null && scale.id !== (pf.scale_id ?? null);
  const today = new Date().toISOString().slice(0, 10);
  const canApplyNow = canApply && !entityChanged && (!effective || effective <= today) && pf?.currency === scale?.currency;
  const label = scale ? `${scale.grade_name || scale.grade_code}, ${scale.scope === 'department' ? scale.department_name : 'all departments'}` : '';

  /** Call after the change was saved. Applies the structure only when HR confirmed it. */
  const afterSave = async () => {
    if (!differs || !confirmed || !scale || !canApplyNow) return;
    try {
      const saved = await putEmployeePay(person.id, { apply_scale: true });
      await addNote.mutateAsync({
        note: `Pay structure applied after ${action}: ${label}, ${formatMoney(scale.gross_minor, scale.currency)} a month. Confirmed by HR.`,
      });
      void qc.invalidateQueries({ queryKey: payrollKeys.all });
      void qc.invalidateQueries({ queryKey: ['people'] });
      toast.success('Pay structure applied', formatMoney(saved.gross_minor ?? scale.gross_minor, scale.currency));
    } catch {
      toast.error('Pay structure not applied', `The ${action} was saved. Apply the pay structure from the Pay tab.`);
    }
  };

  const node = differs && scale ? (
    <div className="rounded-ctl border border-line bg-soft px-3 py-3 text-[13px]" data-testid="pay-change-notice" role="status">
      <p className="font-bold">Pay structure differs</p>
      <p className="mt-1">
        The pay structure for the new level and department ({label}) is{' '}
        <strong data-testid="pay-change-suggested">{formatMoney(scale.gross_minor, scale.currency)}</strong> a month. Current pay is{' '}
        <strong data-testid="pay-change-current">{formatMoney(pf?.gross_minor ?? 0, pf?.currency || scale.currency)}</strong>
        {pf?.pay_source === 'scale' ? ', from another pay structure' : ', set by hand'}. Pay does not change unless you confirm it here.
      </p>
      {canApplyNow ? (
        <label className="mt-2 flex min-h-11 items-start gap-2 font-semibold">
          <input
            type="checkbox"
            data-testid="pay-change-confirm"
            className="mt-1"
            checked={confirmed}
            onChange={(e) => setConfirmed(e.target.checked)}
          />
          <span>Apply this pay structure when I save. A note about it is added to the employee history.</span>
        </label>
      ) : (
        <p className="mt-2 text-muted" data-testid="pay-change-later">
          {canApply
            ? 'Review it on the Pay tab once the change has taken effect.'
            : 'Ask someone with payroll access to review the pay once the change has taken effect.'}
        </p>
      )}
    </div>
  ) : null;

  return { node, afterSave };
}
