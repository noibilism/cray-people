'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { Input, Select } from '@/components/ui/Form';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useConfigList, useSaveConfig } from '@/features/admin-payroll/hooks';
import { CURRENCY_OPTIONS, splitApiError, toMinor } from '@/features/workflow/util';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { useSession } from '@/lib/auth/context';
import { EmployeePicker } from '@/components/admin/workflow/EmployeePicker';
import { FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { str, type ConfigSpec, type FieldSpec } from './configSpecs';

type Values = Record<string, string>;

function initial(spec: ConfigSpec, currency: string): Values {
  const v: Values = { currency };
  for (const f of spec.fields) v[f.name] = f.type === 'select' ? (f.options?.[0]?.value ?? '') : '';
  return v;
}

/** Validate and build the request body. Money fields become `<name>_minor`. */
export function buildBody(spec: ConfigSpec, v: Values): { body: Record<string, unknown>; errors: Values } {
  const errors: Values = {};
  const body: Record<string, unknown> = {};
  const hasMoney = spec.fields.some((f) => f.type === 'money');
  if (hasMoney) body.currency = v.currency;
  for (const f of spec.fields) {
    const raw = (v[f.name] ?? '').trim();
    if (!raw) {
      if (f.required) errors[f.name] = `${f.label} is required`;
      continue;
    }
    if (f.type === 'money') {
      const m = toMinor(raw, v.currency ?? '');
      if (m === null) errors[f.name] = 'Enter an amount like 25000 or 25000.50';
      else body[`${f.name}_minor`] = m;
    } else if (f.type === 'number') {
      const n = Number(raw);
      if (!Number.isFinite(n) || n < 0) errors[f.name] = 'Enter a number';
      else body[f.name] = n;
    } else body[f.name] = raw;
  }
  if (spec.kind === 'deductions' && !errors.amount && !errors.percent) {
    if (v.method === 'fixed' && !body.amount_minor) errors.amount = 'A fixed deduction needs an amount';
    if (v.method === 'percent' && body.percent === undefined)
      errors.percent = 'A percent deduction needs a percent';
  }
  return { body, errors };
}

export function ConfigPanel({ spec, canWrite }: { spec: ConfigSpec; canWrite: boolean }) {
  const q = useConfigList(spec.kind);
  const save = useSaveConfig(spec.kind);
  const rows = q.data?.data ?? [];
  const defaultCurrency = useDefaultCurrency(str(rows[0] ?? { id: '' }, 'currency'));
  const [open, setOpen] = useState(false);
  const [v, setV] = useState<Values>(() => initial(spec, defaultCurrency));
  const [errors, setErrors] = useState<Values>({});
  const [formError, setFormError] = useState<string | null>(null);
  const { can } = useSession();
  const hasMoney = spec.fields.some((f) => f.type === 'money');

  const set = (k: string, val: string) => setV((p) => ({ ...p, [k]: val }));
  const openNew = () => {
    setV(initial(spec, defaultCurrency));
    setErrors({});
    setFormError(null);
    setOpen(true);
  };
  const submit = async () => {
    const { body, errors: errs } = buildBody(spec, v);
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length) return;
    try {
      await save.mutateAsync(body);
      setOpen(false);
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };

  const control = (f: FieldSpec) => {
    const common = { 'data-testid': `field-${f.name}` } as const;
    if (f.type === 'employee')
      return <EmployeePicker name={f.name} value={v[f.name] ?? ''} onChange={(id) => set(f.name, id)} />;
    if (f.type === 'select')
      return (
        <Select {...common} value={v[f.name] ?? ''} onChange={(e) => set(f.name, e.target.value)}>
          {f.options?.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </Select>
      );
    return (
      <Input
        {...common}
        type={f.type === 'date' ? 'date' : 'text'}
        inputMode={f.type === 'money' || f.type === 'number' ? 'decimal' : undefined}
        value={v[f.name] ?? ''}
        onChange={(e) => set(f.name, e.target.value)}
      />
    );
  };

  return (
    <Panel
      title={spec.title}
      description={spec.description}
      actions={
        canWrite && can('payroll:run') ? (
          <Button icon="plus" size="sm" data-testid={`btn-add-${spec.kind}`} onClick={openNew}>
            {spec.addLabel}
          </Button>
        ) : null
      }
    >
      <QueryState
        query={q}
        isEmpty={rows.length === 0}
        empty={{
          title: `No ${spec.title.toLowerCase()} yet`,
          description: `Add a ${spec.noun} to get started.`,
        }}
      >
        <div data-testid={`list-${spec.kind}`}>
          <Table caption={spec.title} minWidth={560}>
            <THead>
              <tr>
                {spec.columns.map((c) => (
                  <Th key={c.key} align={c.align}>
                    {c.header}
                  </Th>
                ))}
              </tr>
            </THead>
            <TBody>
              {rows.map((r) => (
                <Tr key={r.id} data-testid={`row-${spec.kind}`}>
                  {spec.columns.map((c) => (
                    <Td key={c.key} align={c.align}>
                      {c.render(r, defaultCurrency)}
                    </Td>
                  ))}
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      </QueryState>

      <FormDialog
        open={open}
        onClose={() => setOpen(false)}
        testid={spec.kind}
        title={spec.addLabel}
        submitLabel="Save"
        loading={save.isPending}
        error={formError}
        onSubmit={submit}
      >
        {spec.fields.map((f) => (
          <FormField
            key={f.name}
            name={f.name}
            label={f.label}
            hint={f.hint}
            required={f.required}
            error={errors[f.name]}
          >
            {control(f)}
          </FormField>
        ))}
        {hasMoney ? (
          <FormField name="currency" label="Currency" error={errors.currency}>
            <Select
              data-testid="field-currency"
              value={v.currency ?? ''}
              onChange={(e) => set('currency', e.target.value)}
            >
              {[...new Set([defaultCurrency, ...CURRENCY_OPTIONS])].map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </Select>
          </FormField>
        ) : null}
      </FormDialog>
    </Panel>
  );
}
