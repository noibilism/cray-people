'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { FormDialog, PickField, TextField } from '@/components/admin/people/form';
import { useCreatePayScale, usePatchPayScale, usePayScales } from '@/features/admin-payroll/hooks';
import type { PayScale } from '@/features/admin-payroll/schemas';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { fromMinor, splitApiError, toMinor } from '@/features/workflow/util';
import { formatMoney } from '@/lib/format';

/**
 * What each level earns. An amount can apply everywhere or only to one department (and the departments below
 * it). When someone joins, their pay is filled from the best match: their department first, then everywhere.
 */
export function PayStructuresPanel({ canWrite }: { canWrite: boolean }) {
  const scales = usePayScales();
  const rows = scales.data ?? [];
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<PayScale | null>(null);
  const [removing, setRemoving] = useState<PayScale | null>(null);
  return (
    <Panel
      title="Pay structures"
      description="What each level earns, in all departments or in one department. New employees get their pay from here when you pick their level and department; the department amount wins over the all-departments one."
      actions={
        canWrite ? (
          <Button icon="plus" data-testid="btn-add-pay-structure" onClick={() => setAdding(true)}>
            Add pay structure
          </Button>
        ) : null
      }
    >
      <QueryState
        query={scales}
        isEmpty={rows.length === 0}
        empty={{
          title: 'No pay structures yet',
          description: 'Add what each level earns. You can still enter pay by hand on any employee.',
        }}
      >
        <div data-testid="list-pay-structures">
          <Table caption="Pay structures" minWidth={720} maxHeight={560}>
            <THead>
              <tr>
                <Th>Level</Th>
                <Th>Applies to</Th>
                <Th className="text-right">Gross pay per month</Th>
                {canWrite ? <Th className="text-right">Actions</Th> : null}
              </tr>
            </THead>
            <TBody>
              {rows.map((s) => (
                <Tr key={s.id} data-testid="row-pay-structure">
                  <Td>
                    <p className="font-bold">{s.grade_name || s.grade_code}</p>
                    {s.grade_code ? <p className="text-xs text-muted">{s.grade_code}</p> : null}
                  </Td>
                  <Td>
                    {s.scope === 'department' ? (
                      <Chip kind="info">{s.department_name}</Chip>
                    ) : (
                      <Chip kind="neutral">All departments</Chip>
                    )}
                  </Td>
                  <Td className="text-right font-mono" data-testid="pay-structure-amount">
                    {formatMoney(s.gross_minor, s.currency)}
                  </Td>
                  {canWrite ? (
                    <Td className="text-right">
                      <div className="flex justify-end gap-2">
                        <Button variant="outline" size="sm" data-testid="btn-edit-pay-structure" onClick={() => setEditing(s)}>
                          Edit amount
                        </Button>
                        <Button variant="outline" size="sm" data-testid="btn-remove-pay-structure" onClick={() => setRemoving(s)}>
                          Remove
                        </Button>
                      </div>
                    </Td>
                  ) : null}
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      </QueryState>
      <AddPayStructureDialog open={adding} onClose={() => setAdding(false)} />
      {editing ? <EditAmountDialog key={editing.id} scale={editing} onClose={() => setEditing(null)} /> : null}
      {removing ? <RemoveDialog key={removing.id} scale={removing} onClose={() => setRemoving(null)} /> : null}
    </Panel>
  );
}

function AddPayStructureDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const cur = useDefaultCurrency();
  const [v, setV] = useState({ grade: '', department: '', currency: '', amount: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const currency = v.currency || cur;
  const create = useCreatePayScale(() => {
    setV({ grade: '', department: '', currency: '', amount: '' });
    onClose();
  });
  const set = (k: keyof typeof v) => (val: string) => setV((s) => ({ ...s, [k]: val }));
  const submit = () => {
    setFormError(null);
    const errs: Record<string, string> = {};
    if (!v.grade) errs.grade = 'Choose a level';
    const minor = toMinor(v.amount, currency);
    if (minor === null || minor <= 0) errs.gross_minor = 'Enter the gross pay for one month';
    setErrors(errs);
    if (Object.keys(errs).length > 0 || minor === null) return;
    create.mutate(
      { grade: v.grade, department: v.department, currency, gross_minor: minor },
      {
        onError: (e) => {
          const { fields, form } = splitApiError(e);
          setErrors(fields);
          setFormError(form);
        },
      },
    );
  };
  return (
    <FormDialog
      name="pay-structure"
      open={open}
      onClose={onClose}
      title="Add pay structure"
      description="Set what a level earns. Leave the department empty to apply it everywhere."
      submitLabel="Add pay structure"
      loading={create.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <PickField kind="grade" name="grade" label="Level" required value={v.grade} onChange={set('grade')} error={errors.grade} placeholder="Select a level" />
      <PickField
        kind="department"
        name="department"
        label="Department"
        value={v.department}
        onChange={set('department')}
        error={errors.department}
        emptyLabel="All departments"
        clearable
        hint="A department amount also covers the departments below it."
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <PickField kind="currency" name="currency" label="Currency" required value={currency} onChange={set('currency')} error={errors.currency} />
        <TextField
          name="gross_minor"
          label="Gross pay per month"
          required
          value={v.amount}
          onChange={set('amount')}
          error={errors.gross_minor}
          inputMode="decimal"
          autoComplete="off"
        />
      </div>
    </FormDialog>
  );
}

function EditAmountDialog({ scale, onClose }: { scale: PayScale; onClose: () => void }) {
  const [amount, setAmount] = useState(fromMinor(scale.gross_minor, scale.currency));
  const [error, setError] = useState<string | null>(null);
  const patch = usePatchPayScale(scale.id, onClose);
  const submit = () => {
    const minor = toMinor(amount, scale.currency);
    if (minor === null || minor <= 0) {
      setError('Enter the gross pay for one month');
      return;
    }
    setError(null);
    patch.mutate(
      { gross_minor: minor },
      { onError: (e) => setError(splitApiError(e).fields.gross_minor ?? splitApiError(e).form ?? 'Could not save') },
    );
  };
  return (
    <FormDialog
      name="pay-structure-edit"
      open
      onClose={onClose}
      title="Edit amount"
      description="People already on this pay keep it. The new amount is used for new employees and when you apply the structure to someone."
      loading={patch.isPending}
      onSubmit={submit}
    >
      <p className="text-sm font-semibold">
        {scale.grade_name || scale.grade_code} ·{' '}
        {scale.scope === 'department' ? scale.department_name : 'All departments'}
      </p>
      <TextField name="gross_minor" label={`Gross pay per month (${scale.currency})`} required value={amount} onChange={setAmount} error={error} inputMode="decimal" autoComplete="off" />
    </FormDialog>
  );
}

function RemoveDialog({ scale, onClose }: { scale: PayScale; onClose: () => void }) {
  const patch = usePatchPayScale(scale.id, onClose);
  return (
    <FormDialog
      name="pay-structure-remove"
      open
      onClose={onClose}
      title="Remove pay structure"
      description="People already on this pay keep it. New employees at this level will use the next match, or you enter their pay by hand."
      submitLabel="Remove"
      submitVariant="danger"
      loading={patch.isPending}
      onSubmit={() => patch.mutate({ status: 'archived' })}
    >
      <p className="text-sm font-semibold">
        {scale.grade_name || scale.grade_code} ·{' '}
        {scale.scope === 'department' ? scale.department_name : 'All departments'} ·{' '}
        {formatMoney(scale.gross_minor, scale.currency)}
      </p>
    </FormDialog>
  );
}
