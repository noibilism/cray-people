'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { FormDialog, PickField, SelectField } from '@/components/admin/people/form';
import { useComponents, useConfigList, useCreatePayScale, usePatchPayScale, usePayScales } from '@/features/admin-payroll/hooks';
import { defaultDrafts, draftsFromLines, linesFromDrafts, type Draft } from '@/features/admin-payroll/lines';
import { PayLinesEditor } from './PayLinesEditor';
import type { PayScale } from '@/features/admin-payroll/schemas';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { fromMinor, splitApiError } from '@/features/workflow/util';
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
                <Th>Parts</Th>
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
                  <Td className="text-[13px]" data-testid="pay-structure-parts">
                    {(s.lines ?? []).filter((l) => l.kind === 'earning').map((l) => l.name).join(', ') || 'One amount'}
                    {s.structure_name ? (
                      <p className="text-xs text-muted" data-testid="pay-structure-split">
                        Pay split: {s.structure_name}
                      </p>
                    ) : null}
                  </Td>
                  <Td className="text-right font-mono" data-testid="pay-structure-amount">
                    {formatMoney(s.gross_minor, s.currency)}
                  </Td>
                  {canWrite ? (
                    <Td className="text-right">
                      <div className="flex justify-end gap-2">
                        <Button variant="outline" size="sm" data-testid="btn-edit-pay-structure" onClick={() => setEditing(s)}>
                          Edit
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
  const comps = useComponents().data ?? [];
  const splits = (useConfigList('structures').data?.data ?? []).filter((x) => x.status !== 'archived');
  const [v, setV] = useState({ grade: '', department: '', currency: '', structure: '' });
  const [drafts, setDrafts] = useState<Draft[] | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [lineErrors, setLineErrors] = useState<Record<string, string>>({});
  const [linesError, setLinesError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const currency = v.currency || cur;
  const shown = drafts ?? defaultDrafts(comps, currency);
  const create = useCreatePayScale(() => {
    setV({ grade: '', department: '', currency: '', structure: '' });
    setDrafts(null);
    onClose();
  });
  const set = (k: keyof typeof v) => (val: string) => setV((s) => ({ ...s, [k]: val }));
  const submit = () => {
    setFormError(null);
    const errs: Record<string, string> = {};
    if (!v.grade) errs.grade = 'Choose a level';
    const parsed = linesFromDrafts(shown, comps, currency);
    setErrors(errs);
    setLineErrors(parsed.errors);
    setLinesError(parsed.error);
    if (Object.keys(errs).length > 0 || Object.keys(parsed.errors).length > 0 || parsed.error) return;
    create.mutate(
      { grade: v.grade, department: v.department, currency, lines: parsed.lines, ...(v.structure ? { structure: v.structure } : {}) },
      {
        onError: (e) => {
          const { fields, form } = splitApiError(e);
          setErrors(fields);
          setLinesError(fields.lines ?? null);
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
      description="Set what a level earns, part by part. Leave the department empty to apply it everywhere."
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
      <PickField kind="currency" name="currency" label="Currency" required value={currency} onChange={set('currency')} error={errors.currency} />
      <SelectField
        name="structure"
        label="Pay split (optional)"
        value={v.structure}
        onChange={set('structure')}
        error={errors.structure}
        placeholder="No pay split"
        options={splits.map((x) => ({ value: x.id, label: typeof x.name === 'string' && x.name ? x.name : x.id }))}
        hint="The salary structure that employees on this pay are tagged with, for example basic and allowance shares."
      />
      {comps.length === 0 ? (
        <p className="text-[13px] text-muted" data-testid="no-components">
          Add your pay components first (Payroll, Pay components), then come back to set the amounts.
        </p>
      ) : (
        <PayLinesEditor components={comps} drafts={shown} onChange={setDrafts} currency={currency} errors={lineErrors} error={linesError} />
      )}
    </FormDialog>
  );
}

function EditAmountDialog({ scale, onClose }: { scale: PayScale; onClose: () => void }) {
  const comps = useComponents().data ?? [];
  const [drafts, setDrafts] = useState<Draft[] | null>(null);
  const [lineErrors, setLineErrors] = useState<Record<string, string>>({});
  const [linesError, setLinesError] = useState<string | null>(null);
  const patch = usePatchPayScale(scale.id, onClose);
  // a structure made before components existed is one amount: it starts as basic pay
  const initial = (): Draft[] => {
    const fromLines = draftsFromLines(scale.lines, comps, scale.currency);
    if (fromLines.length > 0) return fromLines;
    const basic = comps.find((c) => c.is_basic);
    return basic ? [{ component: basic.id, value: fromMinor(scale.gross_minor, scale.currency) }] : [];
  };
  const shown = drafts ?? initial();
  const submit = () => {
    const parsed = linesFromDrafts(shown, comps, scale.currency);
    setLineErrors(parsed.errors);
    setLinesError(parsed.error);
    if (Object.keys(parsed.errors).length > 0 || parsed.error) return;
    patch.mutate(
      { lines: parsed.lines },
      { onError: (e) => setLinesError(splitApiError(e).fields.lines ?? splitApiError(e).form ?? 'Could not save') },
    );
  };
  return (
    <FormDialog
      name="pay-structure-edit"
      open
      onClose={onClose}
      title="Edit pay structure"
      description="People already on this pay keep it. The new amounts are used for new employees and when you apply the structure to someone."
      loading={patch.isPending}
      onSubmit={submit}
    >
      <p className="text-sm font-semibold">
        {scale.grade_name || scale.grade_code} · {scale.scope === 'department' ? scale.department_name : 'All departments'} · {scale.currency}
      </p>
      {comps.length === 0 ? null : (
        <PayLinesEditor components={comps} drafts={shown} onChange={setDrafts} currency={scale.currency} errors={lineErrors} error={linesError} />
      )}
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
