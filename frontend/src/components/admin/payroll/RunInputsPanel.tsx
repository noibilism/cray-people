'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { Input, Select } from '@/components/ui/Form';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatMoney } from '@/lib/format';
import { useAddInput } from '@/features/admin-payroll/hooks';
import type { RunInput } from '@/features/admin-payroll/schemas';
import { splitApiError, titleCase, toMinor } from '@/features/workflow/util';
import { EmployeePicker } from '@/components/admin/workflow/EmployeePicker';
import { FormField } from '@/components/admin/workflow/dialogs';

/** One-off additions and deductions for this run (draft, calculated or rejected runs only). */
export function RunInputsPanel({
  runId,
  currency,
  inputs,
  editable,
}: {
  runId: string;
  currency: string;
  inputs: RunInput[];
  editable: boolean;
}) {
  const add = useAddInput(runId);
  const [f, setF] = useState({ employee_id: '', kind: 'addition', label: '', amount: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);

  const submit = async () => {
    const errs: Record<string, string> = {};
    if (!f.employee_id) errs.employee_id = 'Choose an employee';
    if (!f.label.trim()) errs.label = 'Describe the input';
    const minor = toMinor(f.amount, currency);
    if (minor === null || minor === 0) errs.amount = 'Enter an amount greater than zero';
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length || minor === null) return;
    try {
      await add.mutateAsync({
        employee_id: f.employee_id,
        kind: f.kind as 'addition' | 'deduction',
        label: f.label.trim(),
        amount_minor: minor,
      });
      setF({ employee_id: '', kind: 'addition', label: '', amount: '' });
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };

  return (
    <Panel
      title="One-off inputs"
      description="Additions and deductions that apply to this run only. Recalculate after changing them."
    >
      {inputs.length === 0 ? (
        <p className="mb-4 rounded-xl bg-page px-4 py-6 text-center text-sm text-muted">
          No one-off inputs on this run.
        </p>
      ) : (
        <div className="mb-5" data-testid="list-run-inputs">
          <Table caption="One-off inputs" minWidth={520}>
            <THead>
              <tr>
                <Th>Employee</Th>
                <Th>Type</Th>
                <Th>Description</Th>
                <Th align="right">Amount</Th>
              </tr>
            </THead>
            <TBody>
              {inputs.map((i, n) => (
                <Tr key={i.id ?? n} data-testid="row-run-input">
                  <Td>{i.employee_name ?? i.employee_id ?? '-'}</Td>
                  <Td>{titleCase(i.kind ?? '')}</Td>
                  <Td>{i.label ?? '-'}</Td>
                  <Td align="right">{formatMoney(i.amount_minor, currency)}</Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      )}
      {editable ? (
        <form
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
          className="grid gap-4 md:grid-cols-2"
          aria-label="Add a one-off input"
        >
          <FormField
            name="employee_id"
            label="Employee"
            required
            error={errors.employee_id}
            className="md:col-span-2"
          >
            <EmployeePicker
              value={f.employee_id}
              onChange={(id) => setF((p) => ({ ...p, employee_id: id }))}
            />
          </FormField>
          <FormField name="kind" label="Type">
            <Select
              data-testid="field-kind"
              value={f.kind}
              onChange={(e) => setF((p) => ({ ...p, kind: e.target.value }))}
            >
              <option value="addition">Addition</option>
              <option value="deduction">Deduction</option>
            </Select>
          </FormField>
          <FormField name="amount" label={`Amount (${currency})`} required error={errors.amount}>
            <Input
              data-testid="field-amount"
              inputMode="decimal"
              value={f.amount}
              onChange={(e) => setF((p) => ({ ...p, amount: e.target.value }))}
            />
          </FormField>
          <FormField name="label" label="Description" required error={errors.label} className="md:col-span-2">
            <Input
              data-testid="field-label"
              value={f.label}
              onChange={(e) => setF((p) => ({ ...p, label: e.target.value }))}
            />
          </FormField>
          {formError ? (
            <p
              data-testid="form-error"
              role="alert"
              className="text-[13px] font-semibold text-bad md:col-span-2"
            >
              {formError}
            </p>
          ) : null}
          <div className="md:col-span-2">
            <Button type="submit" data-testid="btn-add-input" loading={add.isPending} icon="plus">
              Add input
            </Button>
          </div>
        </form>
      ) : (
        <p className="text-[13px] text-muted">Inputs are locked once a run is submitted for approval.</p>
      )}
    </Panel>
  );
}
