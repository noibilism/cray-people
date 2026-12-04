'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { Checkbox } from '@/components/ui/Form';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { FormDialog, PickField, SelectField, TextField } from '@/components/admin/people/form';
import {
  useAddStandardComponents,
  useComponents,
  useCreateComponent,
  usePatchComponent,
  type ComponentBody,
} from '@/features/admin-payroll/hooks';
import { calcLabel, isPercent } from '@/features/admin-payroll/lines';
import type { PayComponent } from '@/features/admin-payroll/schemas';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { fromMinor, splitApiError, toMinor } from '@/features/workflow/util';
import { formatMoney } from '@/lib/format';

/**
 * The parts pay is made of: basic salary, allowances, deductions. Set once for the whole company, or for one
 * entity. Pay structures and employees then pick from this list and give each part an amount.
 */
export function ComponentsPanel({ canWrite }: { canWrite: boolean }) {
  const list = useComponents();
  const rows = list.data ?? [];
  const standard = useAddStandardComponents();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<PayComponent | null>(null);
  const cur = useDefaultCurrency();
  return (
    <Panel
      title="Pay components"
      description="The parts pay is made of: basic salary, allowances such as housing and transport, and deductions such as cooperative or union dues. Set them for everyone, or for one entity. Tax and pension are calculated by the country rules, not set here."
      actions={
        canWrite ? (
          <Button icon="plus" data-testid="btn-add-component" onClick={() => setAdding(true)}>
            Add component
          </Button>
        ) : null
      }
    >
      <QueryState
        query={list}
        isEmpty={rows.length === 0}
        empty={{
          title: 'No pay components yet',
          description: 'Start from the standard set (basic, housing, transport, meal, cooperative, union dues) and change it, or add your own.',
          ...(canWrite
            ? {
                action: (
                  <Button data-testid="btn-add-standard" loading={standard.isPending} onClick={() => standard.mutate(undefined)}>
                    Add the standard set
                  </Button>
                ),
              }
            : {}),
        }}
      >
        <div data-testid="list-components">
          <Table caption="Pay components" minWidth={760} maxHeight={560}>
            <THead>
              <tr>
                <Th>Component</Th>
                <Th>Type</Th>
                <Th>Worked out as</Th>
                <Th>Applies to</Th>
                <Th>Treatment</Th>
                {canWrite ? <Th className="text-right">Actions</Th> : null}
              </tr>
            </THead>
            <TBody>
              {rows.map((c) => (
                <Tr key={c.id} data-testid="row-component">
                  <Td>
                    <p className="font-bold">{c.name}</p>
                    <p className="text-xs text-muted">{c.code}</p>
                  </Td>
                  <Td>
                    <Chip kind={c.kind === 'earning' ? 'good' : 'warn'}>{c.kind === 'earning' ? (c.is_basic ? 'Basic pay' : 'Earning') : 'Deduction'}</Chip>
                  </Td>
                  <Td>
                    {calcLabel(c)}
                    {(c.default_minor ?? 0) > 0 ? <span className="text-muted"> · {formatMoney(c.default_minor ?? 0, cur)}</span> : null}
                    {(c.default_bp ?? 0) > 0 ? <span className="text-muted"> · {(c.default_bp ?? 0) / 100}%</span> : null}
                  </Td>
                  <Td>{c.entity_id ? <Chip kind="info">{c.entity_name}</Chip> : <Chip kind="neutral">All entities</Chip>}</Td>
                  <Td className="text-[13px]">
                    {c.kind === 'earning'
                      ? [c.taxable ? 'Taxable' : 'Not taxed', c.pensionable ? 'Counts for pension' : null, c.prorate ? null : 'Not prorated'].filter(Boolean).join(' · ')
                      : [c.pre_tax ? 'Taken before tax' : 'Taken after tax', c.prorate ? null : 'Not prorated'].filter(Boolean).join(' · ')}
                  </Td>
                  {canWrite ? (
                    <Td className="text-right">
                      <Button variant="outline" size="sm" data-testid="btn-edit-component" onClick={() => setEditing(c)}>
                        Edit
                      </Button>
                    </Td>
                  ) : null}
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      </QueryState>
      <AddComponentDialog open={adding} onClose={() => setAdding(false)} />
      {editing ? <EditComponentDialog key={editing.id} comp={editing} onClose={() => setEditing(null)} /> : null}
    </Panel>
  );
}

function AddComponentDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const cur = useDefaultCurrency();
  const blank = { name: '', code: '', kind: 'earning', calc: 'fixed', value: '', entity: '', taxable: true, pensionable: false, pre_tax: false, prorate: true };
  const [v, setV] = useState(blank);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const create = useCreateComponent(() => {
    setV(blank);
    onClose();
  });
  const set = <K extends keyof typeof blank>(k: K) => (val: (typeof blank)[K]) => setV((s) => ({ ...s, [k]: val }));
  const calcOptions =
    v.kind === 'earning'
      ? [
          { value: 'fixed', label: 'Fixed amount' },
          { value: 'percent_basic', label: 'Percentage of basic' },
        ]
      : [
          { value: 'fixed', label: 'Fixed amount' },
          { value: 'percent_basic', label: 'Percentage of basic' },
          { value: 'percent_gross', label: 'Percentage of gross' },
        ];
  const submit = () => {
    setFormError(null);
    const errs: Record<string, string> = {};
    if (!v.name.trim()) errs.name = 'Give the component a name';
    if (!/^[A-Za-z0-9_-]{1,30}$/.test(v.code.trim())) errs.code = 'Use letters, digits, _ or - (up to 30)';
    const body: ComponentBody = {
      code: v.code.trim(),
      name: v.name.trim(),
      kind: v.kind as 'earning' | 'deduction',
      calc: v.calc as 'fixed' | 'percent_basic' | 'percent_gross',
      taxable: v.taxable,
      pensionable: v.pensionable,
      pre_tax: v.pre_tax,
      prorate: v.prorate,
    };
    if (v.value.trim()) {
      if (v.calc === 'fixed') {
        const m = toMinor(v.value, cur);
        if (m === null) errs.default_minor = 'Enter an amount';
        else body.default_minor = m;
      } else {
        const p = Number(v.value.replace('%', ''));
        if (!Number.isFinite(p) || p < 0 || p > 100) errs.default_bp = 'Enter a percentage from 0 to 100';
        else body.default_bp = Math.round(p * 100);
      }
    }
    if (v.entity) body.entity = v.entity;
    setErrors(errs);
    if (Object.keys(errs).length > 0) return;
    create.mutate(body, {
      onError: (e) => {
        const { fields, form } = splitApiError(e);
        setErrors(fields);
        setFormError(form);
      },
    });
  };
  return (
    <FormDialog
      name="component"
      open={open}
      onClose={onClose}
      title="Add pay component"
      description="A part of pay. You give it an amount on each pay structure and employee."
      submitLabel="Add component"
      loading={create.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="name" label="Name" required value={v.name} onChange={set('name')} error={errors.name} placeholder="Housing allowance" />
        <TextField name="code" label="Code" required value={v.code} onChange={set('code')} error={errors.code} placeholder="HOUSING" hint="Short, no spaces. Cannot be changed later." />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          name="kind"
          label="Type"
          value={v.kind}
          onChange={(k) => setV((s) => ({ ...s, kind: k, calc: s.calc === 'percent_gross' && k === 'earning' ? 'fixed' : s.calc, taxable: k === 'earning', pre_tax: false }))}
          options={[
            { value: 'earning', label: 'Earning (adds to pay)' },
            { value: 'deduction', label: 'Deduction (taken from pay)' },
          ]}
        />
        <SelectField name="calc" label="Worked out as" value={v.calc} onChange={set('calc')} options={calcOptions} error={errors.calc} />
      </div>
      <TextField
        name="default_value"
        label={v.calc === 'fixed' ? `Usual amount (${cur}), optional` : 'Usual percentage, optional'}
        value={v.value}
        onChange={set('value')}
        error={errors.default_minor ?? errors.default_bp}
        inputMode="decimal"
        autoComplete="off"
        hint="Pre-fills the line when you add this component to a structure or an employee."
      />
      <PickField kind="entity" name="entity" label="Applies to" value={v.entity} onChange={set('entity')} error={errors.entity} emptyLabel="All entities" clearable hint="Leave empty for every entity of the company." />
      <div className="flex flex-col gap-2.5">
        {v.kind === 'earning' ? (
          <>
            <Checkbox label="Taxable" checked={v.taxable} onChange={(e) => set('taxable')(e.target.checked)} data-testid="chk-taxable" />
            <Checkbox label="Counts for pension" checked={v.pensionable} onChange={(e) => set('pensionable')(e.target.checked)} data-testid="chk-pensionable" />
          </>
        ) : (
          <Checkbox label="Taken before tax" description="Reduces taxable pay, like a voluntary pension." checked={v.pre_tax} onChange={(e) => set('pre_tax')(e.target.checked)} data-testid="chk-pre-tax" />
        )}
        <Checkbox label="Prorated for part months" description="Joiners and leavers get a share of it by days worked." checked={v.prorate} onChange={(e) => set('prorate')(e.target.checked)} data-testid="chk-prorate" />
      </div>
    </FormDialog>
  );
}

function EditComponentDialog({ comp, onClose }: { comp: PayComponent; onClose: () => void }) {
  const cur = useDefaultCurrency();
  const [v, setV] = useState({
    name: comp.name,
    value: isPercent(comp) ? String((comp.default_bp ?? 0) / 100) : fromMinor(comp.default_minor ?? 0, cur),
    taxable: comp.taxable,
    pensionable: comp.pensionable,
    pre_tax: comp.pre_tax,
    prorate: comp.prorate,
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const patch = usePatchComponent(comp.id, onClose);
  const archive = usePatchComponent(comp.id, onClose);
  const save = () => {
    setFormError(null);
    const body: ComponentBody = { name: v.name.trim(), prorate: v.prorate };
    const errs: Record<string, string> = {};
    if (!body.name) errs.name = 'Give the component a name';
    if (isPercent(comp)) {
      const p = Number(v.value.replace('%', '') || '0');
      if (!Number.isFinite(p) || p < 0 || p > 100) errs.default_bp = 'Enter a percentage from 0 to 100';
      else body.default_bp = Math.round(p * 100);
    } else {
      const m = v.value.trim() ? toMinor(v.value, cur) : 0;
      if (m === null) errs.default_minor = 'Enter an amount';
      else body.default_minor = m;
    }
    if (comp.kind === 'earning') {
      body.taxable = v.taxable;
      body.pensionable = v.pensionable;
    } else {
      body.pre_tax = v.pre_tax;
    }
    setErrors(errs);
    if (Object.keys(errs).length > 0) return;
    patch.mutate(body, {
      onError: (e) => {
        const s = splitApiError(e);
        setErrors(s.fields);
        setFormError(s.form);
      },
    });
  };
  return (
    <FormDialog
      name="component-edit"
      open
      onClose={onClose}
      title={`Edit ${comp.name}`}
      description="Changes to taxable, pension and prorating apply to everyone who has this component from the next payroll calculation."
      loading={patch.isPending}
      formError={formError}
      onSubmit={save}
    >
      <TextField name="name" label="Name" required value={v.name} onChange={(x) => setV((s) => ({ ...s, name: x }))} error={errors.name} />
      <TextField
        name="default_value"
        label={isPercent(comp) ? 'Usual percentage' : `Usual amount (${cur})`}
        value={v.value}
        onChange={(x) => setV((s) => ({ ...s, value: x }))}
        error={errors.default_minor ?? errors.default_bp}
        inputMode="decimal"
        autoComplete="off"
      />
      <div className="flex flex-col gap-2.5">
        {comp.kind === 'earning' ? (
          <>
            <Checkbox label="Taxable" checked={v.taxable} onChange={(e) => setV((s) => ({ ...s, taxable: e.target.checked }))} data-testid="chk-taxable" />
            <Checkbox label="Counts for pension" checked={v.pensionable} onChange={(e) => setV((s) => ({ ...s, pensionable: e.target.checked }))} data-testid="chk-pensionable" />
          </>
        ) : (
          <Checkbox label="Taken before tax" checked={v.pre_tax} onChange={(e) => setV((s) => ({ ...s, pre_tax: e.target.checked }))} data-testid="chk-pre-tax" />
        )}
        <Checkbox label="Prorated for part months" checked={v.prorate} onChange={(e) => setV((s) => ({ ...s, prorate: e.target.checked }))} data-testid="chk-prorate" />
      </div>
      {!comp.is_basic ? (
        <div className="border-t border-line pt-3">
          <Button type="button" variant="outline" size="sm" data-testid="btn-archive-component" loading={archive.isPending} onClick={() => archive.mutate({ status: 'archived' })}>
            Stop using this component
          </Button>
          <p className="mt-1.5 text-xs text-muted">It stops being paid to anyone who has it. Earlier payslips are not changed.</p>
        </div>
      ) : null}
    </FormDialog>
  );
}
