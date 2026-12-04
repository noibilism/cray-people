'use client';

import { useEffect, useState } from 'react';
import { Button, Chip, EmptyState, ErrorState, SkeletonRows, Table, TBody, Td, Th, THead, Tr, useToast } from '@/components/ui';
import { useRefList, useSaveRef, type RefRow } from '@/features/settings/hooks';
import type { RefKind } from '@/features/settings/schemas';
import { errorMessage, isApiError } from '@/lib/errors';
import { FormDialog, PickField, SelectField, TextField, CanSettings } from '../people/form';

interface FieldDef {
  name: string;
  label: string;
  required?: boolean;
  type?: 'text' | 'number' | 'entity' | 'country' | 'currency' | 'active' | 'status';
  hint?: string;
}
interface Cfg {
  kind: RefKind;
  singular: string;
  title: string;
  fields: FieldDef[];
  columns: string[];
}

export const REF_CONFIG: Cfg[] = [
  {
    kind: 'entities', singular: 'entity', title: 'Entities',
    fields: [
      { name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }, { name: 'legal_name', label: 'Legal name' },
      { name: 'country', label: 'Country', type: 'country', required: true }, { name: 'currency', label: 'Currency', type: 'currency', required: true },
      { name: 'timezone', label: 'Time zone' }, { name: 'reg_number', label: 'Registration number' }, { name: 'address', label: 'Address' }, { name: 'status', label: 'Status', type: 'status' },
    ],
    columns: ['name', 'code', 'country', 'currency', 'status'],
  },
  { kind: 'departments', singular: 'department', title: 'Departments', fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }, { name: 'entity_id', label: 'Entity', type: 'entity' }, { name: 'active', label: 'Status', type: 'active' }], columns: ['name', 'code', 'active'] },
  { kind: 'grades', singular: 'grade', title: 'Grades', fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }, { name: 'level', label: 'Level', type: 'number' }, { name: 'active', label: 'Status', type: 'active' }], columns: ['name', 'code', 'level', 'active'] },
  { kind: 'locations', singular: 'location', title: 'Locations', fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }, { name: 'entity_id', label: 'Entity', type: 'entity' }, { name: 'city', label: 'City' }, { name: 'country', label: 'Country', type: 'country' }, { name: 'timezone', label: 'Time zone' }, { name: 'address', label: 'Address' }, { name: 'active', label: 'Status', type: 'active' }], columns: ['name', 'code', 'city', 'country', 'active'] },
  { kind: 'cost-centres', singular: 'cost-centre', title: 'Cost centres', fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }, { name: 'entity_id', label: 'Entity', type: 'entity' }, { name: 'active', label: 'Status', type: 'active' }], columns: ['name', 'code', 'active'] },
];

const label = (s: string) => s.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase());
const cell = (row: RefRow, col: string) => {
  const v = row[col];
  if (col === 'active') return <Chip kind={v === false ? 'neutral' : 'good'}>{v === false ? 'Inactive' : 'Active'}</Chip>;
  if (col === 'status') return <Chip kind={v === 'inactive' ? 'neutral' : 'good'}>{v === 'inactive' ? 'Inactive' : 'Active'}</Chip>;
  return v == null || v === '' ? '-' : String(v);
};

export function RefSection({ cfg }: { cfg: Cfg }) {
  const q = useRefList(cfg.kind);
  const [editing, setEditing] = useState<RefRow | 'new' | null>(null);
  return (
    <div data-testid={`ref-${cfg.kind}`} className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-base font-extrabold">{cfg.title}</h3>
        <CanSettings>
          <Button size="sm" icon="plus" data-testid={`btn-new-${cfg.singular}`} onClick={() => setEditing('new')}>
            Add {cfg.singular.replace('-', ' ')}
          </Button>
        </CanSettings>
      </div>
      <div data-testid={`list-${cfg.kind}`}>
        {q.isLoading ? (
          <SkeletonRows rows={4} />
        ) : q.isError ? (
          <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />
        ) : (q.data ?? []).length === 0 ? (
          <EmptyState icon="grid" title={`No ${cfg.title.toLowerCase()} yet`} description="Add the first one to use it on employee records." />
        ) : (
          <Table caption={cfg.title} minWidth={560}>
            <THead>
              <Tr>
                {cfg.columns.map((c) => (
                  <Th key={c}>{label(c === 'active' ? 'status' : c)}</Th>
                ))}
                <Th>
                  <span className="sr-only">Actions</span>
                </Th>
              </Tr>
            </THead>
            <TBody>
              {(q.data ?? []).map((r) => (
                <Tr key={r.id} data-testid={`row-${cfg.kind}`}>
                  {cfg.columns.map((c) => (
                    <Td key={c} className={c === 'name' ? 'font-bold' : ''}>
                      {cell(r, c)}
                    </Td>
                  ))}
                  <Td align="right">
                    <CanSettings>
                      <Button size="sm" variant="ghost" data-testid="btn-edit" aria-label={`Edit ${String(r.name ?? r.id)}`} onClick={() => setEditing(r)}>
                        Edit
                      </Button>
                    </CanSettings>
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
      </div>
      <RefDialog cfg={cfg} editing={editing} onClose={() => setEditing(null)} />
    </div>
  );
}

function RefDialog({ cfg, editing, onClose }: { cfg: Cfg; editing: RefRow | 'new' | null; onClose: () => void }) {
  const toast = useToast();
  const save = useSaveRef(cfg.kind);
  const [v, setV] = useState<Record<string, string>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const row = editing && editing !== 'new' ? editing : null;

  useEffect(() => {
    if (!editing) return;
    const init: Record<string, string> = {};
    for (const f of cfg.fields) {
      const raw = row?.[f.name];
      init[f.name] = f.type === 'active' ? (raw === false ? 'false' : 'true') : f.type === 'status' ? String(raw ?? 'active') : raw == null ? '' : String(raw);
    }
    setV(init);
    setErrors({});
    setFormError(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editing]);

  const submit = () => {
    const e: Record<string, string> = {};
    for (const f of cfg.fields) if (f.required && !v[f.name]?.trim()) e[f.name] = `${f.label.replace(/ \(.*\)/, '')} is required`;
    setErrors(e);
    if (Object.keys(e).length) return;
    const body: Record<string, unknown> = {};
    for (const f of cfg.fields) {
      const val = v[f.name] ?? '';
      if (f.type === 'active') body[f.name] = val !== 'false';
      else if (f.type === 'number') {
        if (val !== '') body[f.name] = Number(val);
      } else if (val.trim() !== '' || row) body[f.name] = val.trim() === '' ? null : val.trim();
    }
    save.mutate(
      { id: row?.id, body },
      {
        onSuccess: () => {
          toast.success(`${label(cfg.singular.replace('-', ' '))} saved`);
          onClose();
        },
        onError: (err) => {
          if (isApiError(err) && err.isValidation && Object.keys(err.fieldErrors).length) setErrors(err.fieldErrors);
          else if (isApiError(err) && err.code === 'conflict') setErrors({ code: err.message });
          else setFormError(errorMessage(err));
        },
      },
    );
  };

  return (
    <FormDialog
      name={cfg.singular}
      open={editing !== null}
      onClose={onClose}
      title={`${row ? 'Edit' : 'Add'} ${cfg.singular.replace('-', ' ')}`}
      loading={save.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {cfg.fields.map((f) => {
          const common = { name: f.name, label: f.label, error: errors[f.name], value: v[f.name] ?? '', onChange: (x: string) => setV((s) => ({ ...s, [f.name]: x })) };
          if (f.type === 'entity')
            return <PickField key={f.name} kind="entity" {...common} emptyLabel="Group wide" />;
          if (f.type === 'country' || f.type === 'currency')
            return <PickField key={f.name} kind={f.type} {...common} required={Boolean(f.required)} clearable={!f.required} />;
          if (f.type === 'active')
            return <SelectField key={f.name} {...common} options={[{ value: 'true', label: 'Active' }, { value: 'false', label: 'Inactive' }]} />;
          if (f.type === 'status')
            return <SelectField key={f.name} {...common} options={[{ value: 'active', label: 'Active' }, { value: 'inactive', label: 'Inactive' }]} />;
          return <TextField key={f.name} {...common} type={f.type === 'number' ? 'number' : 'text'} required={Boolean(f.required)} />;
        })}
      </div>
    </FormDialog>
  );
}
