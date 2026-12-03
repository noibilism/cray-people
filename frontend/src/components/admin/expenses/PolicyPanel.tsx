'use client';

import { useEffect, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { Input } from '@/components/ui/Form';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useSession } from '@/lib/auth/context';
import { useExpensePolicy, useSavePolicy } from '@/features/admin-expenses/hooks';
import { fromMinor, splitApiError, toMinor } from '@/features/workflow/util';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { FormField } from '@/components/admin/workflow/dialogs';
import { QueryState } from '@/components/admin/workflow/QueryState';

interface Row {
  category: string;
  name: string;
  perClaim: string;
  perMonth: string;
}

/** Limits per category plus receipt threshold and submission window. */
export function PolicyPanel() {
  const q = useExpensePolicy();
  const save = useSavePolicy();
  const { can } = useSession();
  const editable = can('expenses:policy');
  const cur = useDefaultCurrency(q.data?.currency);
  const [receipt, setReceipt] = useState('');
  const [windowDays, setWindowDays] = useState('');
  const [rows, setRows] = useState<Row[]>([]);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    const p = q.data;
    if (!p) return;
    setReceipt(fromMinor(p.receipt_required_above_minor, cur));
    setWindowDays(p.submission_window_days == null ? '' : String(p.submission_window_days));
    setRows(
      (p.limits ?? []).map((l) => ({
        category: l.category,
        name: l.category_name ?? l.category,
        perClaim: fromMinor(l.per_claim_minor, cur),
        perMonth: fromMinor(l.per_month_minor, cur),
      })),
    );
  }, [q.data, cur]);

  const submit = async () => {
    const errs: Record<string, string> = {};
    const rec = receipt.trim() ? toMinor(receipt, cur) : null;
    if (receipt.trim() && rec === null) errs.receipt = 'Enter an amount like 5000';
    const days = windowDays.trim() ? Number(windowDays) : null;
    if (days !== null && (!Number.isInteger(days) || days < 1)) errs.window = 'Enter a whole number of days';
    const limits = rows.map((r, i) => {
      const c = r.perClaim.trim() ? toMinor(r.perClaim, cur) : null;
      const m = r.perMonth.trim() ? toMinor(r.perMonth, cur) : null;
      if (r.perClaim.trim() && c === null) errs[`claim-${i}`] = 'Invalid amount';
      if (r.perMonth.trim() && m === null) errs[`month-${i}`] = 'Invalid amount';
      return { category: r.category, per_claim_minor: c, per_month_minor: m };
    });
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length) return;
    try {
      await save.mutateAsync({
        currency: cur,
        receipt_required_above_minor: rec,
        submission_window_days: days,
        limits,
      });
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };

  const setRow = (i: number, patch: Partial<Row>) =>
    setRows((p) => p.map((r, n) => (n === i ? { ...r, ...patch } : r)));

  return (
    <Panel
      title="Policy limits"
      description={`Amounts are in ${cur}. Claims above a limit are flagged, not blocked.`}
    >
      <QueryState query={q} isEmpty={false}>
        <form
          data-testid="policy-limits"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
          className="space-y-5"
        >
          <div className="grid gap-4 sm:grid-cols-2">
            <FormField name="receipt" label="Receipt required above" error={errors.receipt}>
              <Input
                data-testid="field-receipt"
                inputMode="decimal"
                disabled={!editable}
                value={receipt}
                onChange={(e) => setReceipt(e.target.value)}
              />
            </FormField>
            <FormField name="window" label="Submission window (days)" error={errors.window}>
              <Input
                data-testid="field-window"
                inputMode="numeric"
                disabled={!editable}
                value={windowDays}
                onChange={(e) => setWindowDays(e.target.value)}
              />
            </FormField>
          </div>
          {rows.length > 0 ? (
            <Table caption="Limits by category" minWidth={520}>
              <THead>
                <tr>
                  <Th>Category</Th>
                  <Th>Per claim</Th>
                  <Th>Per month</Th>
                </tr>
              </THead>
              <TBody>
                {rows.map((r, i) => (
                  <Tr key={r.category} data-testid="row-policy-limit">
                    <Td className="font-bold">{r.name}</Td>
                    <Td>
                      <Input
                        aria-label={`${r.name} limit per claim`}
                        inputMode="decimal"
                        disabled={!editable}
                        value={r.perClaim}
                        aria-invalid={Boolean(errors[`claim-${i}`]) || undefined}
                        onChange={(e) => setRow(i, { perClaim: e.target.value })}
                      />
                    </Td>
                    <Td>
                      <Input
                        aria-label={`${r.name} limit per month`}
                        inputMode="decimal"
                        disabled={!editable}
                        value={r.perMonth}
                        aria-invalid={Boolean(errors[`month-${i}`]) || undefined}
                        onChange={(e) => setRow(i, { perMonth: e.target.value })}
                      />
                    </Td>
                  </Tr>
                ))}
              </TBody>
            </Table>
          ) : (
            <p className="text-sm text-muted">No category limits yet. Add categories first.</p>
          )}
          {formError ? (
            <p data-testid="form-error" role="alert" className="text-[13px] font-semibold text-bad">
              {formError}
            </p>
          ) : null}
          {Object.keys(errors).some((k) => k.startsWith('claim-') || k.startsWith('month-')) ? (
            <p role="alert" className="text-[13px] font-semibold text-bad">
              Fix the highlighted limits before saving.
            </p>
          ) : null}
          {editable ? (
            <Button type="submit" data-testid="btn-save-policy" loading={save.isPending}>
              Save limits
            </Button>
          ) : (
            <p className="text-[13px] text-muted">You can view limits but not change them.</p>
          )}
        </form>
      </QueryState>
    </Panel>
  );
}
