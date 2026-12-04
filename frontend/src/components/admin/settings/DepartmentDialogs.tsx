'use client';

import { useEffect, useMemo, useState } from 'react';
import { Button, Modal, useToast } from '@/components/ui';
import { useDepartmentNodes } from '@/features/refs/hooks';
import {
  invalidParentIds,
  parseDeleteBlocker,
  subtreeIds,
  useCreateDepartment,
  useDeleteDepartment,
  useUpdateDepartment,
  type DeleteBlocker,
  type DeptNode,
} from '@/features/departments';
import { errorMessage, isApiError } from '@/lib/errors';
import { FormDialog, PickField, SelectField, TextField } from '../people/form';

const REASONS: Record<string, string> = {
  self_parent: 'A department cannot be its own parent.',
  cycle: 'That department sits below this one, so moving here would create a loop.',
  parent_not_found: 'That parent department no longer exists. Refresh and choose again.',
  parent_inactive: 'That parent department is inactive. Activate it or choose another.',
  max_depth: 'That would nest departments more than 8 levels deep.',
};

/** Maps a 422/409 from a department write to field errors and a form level message. */
function writeErrors(e: unknown): { fields: Record<string, string>; form: string | null } {
  if (isApiError(e)) {
    if (e.isValidation) {
      const fields = { ...e.fieldErrors };
      const reason = typeof e.details.reason === 'string' ? e.details.reason : '';
      if (fields.parent_id && REASONS[reason]) fields.parent_id = REASONS[reason]!;
      if (Object.keys(fields).length) return { fields, form: null };
    }
    if (e.code === 'conflict') return { fields: { code: 'This code is already used by another department' }, form: null };
  }
  return { fields: {}, form: errorMessage(e) };
}

/** Parent picker that leaves out the department itself, everything below it and anything the server would refuse. */
function ParentField({
  selfId,
  value,
  onChange,
  error,
  label = 'Parent department',
  emptyLabel = 'Top level (no parent)',
}: {
  selfId?: string | undefined;
  value: string;
  onChange: (v: string) => void;
  error?: string | undefined;
  label?: string;
  emptyLabel?: string;
}) {
  const all = useDepartmentNodes();
  const excluded = useMemo(
    () => (selfId && all.data ? invalidParentIds(all.data, selfId) : new Set<string>()),
    [all.data, selfId],
  );
  return (
    <PickField
      kind="department"
      name="parent_id"
      label={label}
      value={value}
      onChange={onChange}
      error={error}
      emptyLabel={emptyLabel}
      excludeIds={excluded}
    />
  );
}

export type EditTarget =
  | { mode: 'create'; parentId: string }
  | { mode: 'edit'; node: DeptNode };

export function DepartmentFormDialog({ target, onClose, onSaved }: { target: EditTarget | null; onClose: () => void; onSaved?: (id: string) => void }) {
  const toast = useToast();
  const create = useCreateDepartment();
  const update = useUpdateDepartment();
  const [v, setV] = useState({ name: '', code: '', entity_id: '', parent_id: '', active: 'true' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const node = target?.mode === 'edit' ? target.node : null;

  useEffect(() => {
    if (!target) return;
    setErrors({});
    setFormError(null);
    setV(
      target.mode === 'edit'
        ? {
            name: target.node.name,
            code: target.node.code,
            entity_id: target.node.entity_id ?? '',
            parent_id: target.node.parent_id ?? '',
            active: target.node.active ? 'true' : 'false',
          }
        : { name: '', code: '', entity_id: '', parent_id: target.parentId, active: 'true' },
    );
  }, [target]);

  const submit = () => {
    const e: Record<string, string> = {};
    if (!v.name.trim()) e.name = 'Name is required';
    if (!v.code.trim()) e.code = 'Code is required';
    else if (!/^[A-Za-z0-9._-]{1,40}$/.test(v.code.trim())) e.code = 'Use 1 to 40 letters, digits, dots, dashes or underscores';
    setErrors(e);
    setFormError(null);
    if (Object.keys(e).length) return;
    const done = (id: string) => {
      toast.success(node ? 'Department saved' : 'Department added');
      onSaved?.(id);
      onClose();
    };
    const fail = (err: unknown) => {
      const m = writeErrors(err);
      setErrors(m.fields);
      setFormError(m.form);
    };
    if (node) {
      const body: Record<string, unknown> = {
        name: v.name.trim(),
        code: v.code.trim(),
        entity_id: v.entity_id || null,
        active: v.active !== 'false',
      };
      // Only a changed parent is a move; sending it unchanged would still lock and re-check the whole tree.
      if (v.parent_id !== (node.parent_id ?? '')) body.parent_id = v.parent_id || null;
      update.mutate({ id: node.id, body }, { onSuccess: (r) => done(r.id), onError: fail });
    } else {
      create.mutate(
        {
          name: v.name.trim(),
          code: v.code.trim(),
          ...(v.entity_id ? { entity_id: v.entity_id } : {}),
          ...(v.parent_id ? { parent_id: v.parent_id } : {}),
        },
        { onSuccess: (r) => done(r.id), onError: fail },
      );
    }
  };

  const set = (k: keyof typeof v) => (x: string) => setV((s) => ({ ...s, [k]: x }));
  const title = node ? `Edit ${node.name}` : v.parent_id ? 'Add sub department' : 'Add top level department';
  return (
    <FormDialog
      name="department"
      open={target !== null}
      onClose={onClose}
      title={title}
      description={node ? 'Changing the parent moves this department and everything below it.' : undefined}
      loading={create.isPending || update.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="name" label="Name" required value={v.name} onChange={set('name')} error={errors.name} />
        <TextField name="code" label="Code" required value={v.code} onChange={set('code')} error={errors.code} hint="Unique, used in imports and reports." />
        <PickField kind="entity" name="entity_id" label="Entity" value={v.entity_id} onChange={set('entity_id')} emptyLabel="Group wide" error={errors.entity_id} />
        <ParentField selfId={node?.id} value={v.parent_id} onChange={set('parent_id')} error={errors.parent_id} />
        {node ? (
          <SelectField
            name="active"
            label="Status"
            value={v.active}
            onChange={set('active')}
            options={[{ value: 'true', label: 'Active' }, { value: 'false', label: 'Inactive' }]}
          />
        ) : null}
      </div>
    </FormDialog>
  );
}

export function DepartmentMoveDialog({ node, onClose }: { node: DeptNode | null; onClose: () => void }) {
  const toast = useToast();
  const update = useUpdateDepartment();
  const [parent, setParent] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (!node) return;
    setParent(node.parent_id ?? '');
    setError(null);
    setFormError(null);
    // Keyed on the id: a background refetch hands over a new object and must not reset what the person typed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [node?.id]);
  const submit = () => {
    if (!node) return;
    setError(null);
    setFormError(null);
    if (parent === (node.parent_id ?? '')) return setError('Choose a different parent to move this department.');
    update.mutate(
      { id: node.id, body: { parent_id: parent || null } },
      {
        onSuccess: () => {
          toast.success('Department moved', `${node.name} and its sub departments now sit under ${parent ? 'the new parent' : 'the top level'}.`);
          onClose();
        },
        onError: (e) => {
          const m = writeErrors(e);
          setError(m.fields.parent_id ?? null);
          setFormError(m.fields.parent_id ? null : (m.form ?? Object.values(m.fields)[0] ?? null));
        },
      },
    );
  };
  return (
    <FormDialog
      name="move-department"
      open={node !== null}
      onClose={onClose}
      title={node ? `Move ${node.name}` : 'Move department'}
      description={
        node && node.child_count > 0
          ? 'Its sub departments move with it and their paths change.'
          : 'Choose the department it should sit under.'
      }
      submitLabel="Move"
      loading={update.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <ParentField selfId={node?.id} label="New parent" value={parent} onChange={setParent} error={error ?? undefined} />
    </FormDialog>
  );
}

export function DepartmentActiveDialog({ node, onClose }: { node: DeptNode | null; onClose: () => void }) {
  const toast = useToast();
  const update = useUpdateDepartment();
  const [error, setError] = useState<string | null>(null);
  useEffect(() => setError(null), [node?.id]);
  const activating = node ? !node.active : false;
  return (
    <Modal
      open={node !== null}
      onClose={onClose}
      title={node ? `${activating ? 'Activate' : 'Deactivate'} ${node.name}?` : ''}
      description={
        activating
          ? 'It becomes available again in pickers and filters.'
          : 'It stays on existing records and in reports, but can no longer be chosen for new ones. Sub departments are not changed.'
      }
    >
      <div data-testid="dialog-confirm" className="flex flex-col gap-4">
        {error ? (
          <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">
            {error}
          </p>
        ) : null}
        <div className="flex flex-wrap justify-end gap-2.5 border-t border-line pt-4">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant={activating ? 'primary' : 'danger'}
            data-testid="btn-confirm"
            loading={update.isPending}
            onClick={() =>
              node &&
              update.mutate(
                { id: node.id, body: { active: activating } },
                {
                  onSuccess: () => {
                    toast.success(activating ? 'Department activated' : 'Department deactivated');
                    onClose();
                  },
                  onError: (e) => setError(errorMessage(e)),
                },
              )
            }
          >
            {activating ? 'Activate' : 'Deactivate'}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

const USAGE_LABEL: Record<string, string> = {
  vacancies: 'vacancies',
  surveys: 'surveys',
  news: 'news audiences',
  policies: 'policy audiences',
  learning: 'learning assignments',
  expenses: 'expense claims',
  performance: 'performance reviews',
  survey_responses: 'survey responses',
};
const usageLabel = (k: string) => USAGE_LABEL[k] ?? k.replace(/_/g, ' ');
const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/**
 * Delete flow. Step 1 confirms and tries a plain DELETE. A 409 turns into step 2 that explains the blockers:
 * people and sub departments can be moved to another department (`reassign_to`), departments used by other
 * records can only be deactivated.
 */
export function DepartmentDeleteDialog({
  node,
  onClose,
  onDeactivate,
}: {
  node: DeptNode | null;
  onClose: () => void;
  onDeactivate: (node: DeptNode) => void;
}) {
  const toast = useToast();
  const del = useDeleteDepartment();
  const all = useDepartmentNodes();
  const [blocker, setBlocker] = useState<DeleteBlocker | null>(null);
  const [target, setTarget] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    setBlocker(null);
    setTarget('');
    setError(null);
    setFormError(null);
  }, [node?.id]);

  // The target may not be the department, anything inside it (it goes away) or an inactive department.
  const excluded = useMemo(() => {
    if (!node || !all.data) return new Set<string>();
    const out = subtreeIds(all.data, node.id);
    for (const d of all.data) if (!d.active) out.add(d.id);
    return out;
  }, [all.data, node]);

  const run = (reassignTo?: string) => {
    if (!node) return;
    setError(null);
    setFormError(null);
    del.mutate(
      { id: node.id, reassignTo },
      {
        onSuccess: () => {
          toast.success('Department deleted', reassignTo ? 'People and sub departments were moved.' : undefined);
          onClose();
        },
        onError: (e) => {
          if (isApiError(e) && e.status === 409) {
            setBlocker(parseDeleteBlocker(e.details));
            return;
          }
          if (isApiError(e) && e.isValidation && e.fieldErrors.reassign_to) {
            setError(e.fieldErrors.reassign_to);
            return;
          }
          setFormError(errorMessage(e));
        },
      },
    );
  };

  const inUse = blocker?.reason === 'in_use';
  const moves = blocker && !inUse;
  const usage = blocker ? Object.entries(blocker.usage).filter(([, n]) => n > 0) : [];
  const parts = blocker
    ? [
        blocker.children > 0 ? plural(blocker.children, 'sub department') : '',
        blocker.employees > 0 ? plural(blocker.employees, 'person', 'people') : '',
      ].filter(Boolean)
    : [];

  return (
    <Modal
      open={node !== null}
      onClose={onClose}
      title={node ? `Delete ${node.name}?` : 'Delete department'}
      description={blocker ? undefined : 'This cannot be undone.'}
    >
      <div data-testid="dialog-delete-department" className="flex flex-col gap-4">
        {formError ? (
          <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">
            {formError}
          </p>
        ) : null}
        {!blocker ? (
          <p className="text-sm text-muted">
            {node?.path ? <span className="font-bold text-navy">{node.path}</span> : null}
            {node && (node.child_count > 0 || node.employee_count_total > 0)
              ? ` has ${[
                  node.child_count > 0 ? plural(node.child_count, 'sub department') : '',
                  node.employee_count_total > 0 ? plural(node.employee_count_total, 'person', 'people') : '',
                ]
                  .filter(Boolean)
                  .join(' and ')}. You will be asked where they should go.`
              : ' will be removed.'}
          </p>
        ) : (
          <div data-testid="delete-blockers" className="flex flex-col gap-3 text-sm">
            <p role="alert" className="rounded-ctl bg-warn-bg px-3 py-2 font-semibold text-warn">
              {inUse
                ? 'This department is still used by other records, so it cannot be deleted.'
                : `${node?.name ?? 'This department'} still has ${parts.join(' and ')}${
                    blocker.reason === 'has_children' ? '' : ' (people counted including sub departments)'
                  }.`}
            </p>
            {inUse ? (
              <>
                {usage.length > 0 ? (
                  <ul data-testid="delete-usage" className="list-disc pl-5 text-muted">
                    {usage.map(([k, n]) => (
                      <li key={k}>
                        {n} {usageLabel(k)}
                      </li>
                    ))}
                  </ul>
                ) : null}
                <p className="text-muted">Deactivate it instead. It stays on those records and cannot be chosen for new ones.</p>
              </>
            ) : (
              <>
                <p className="text-muted">
                  Choose where the people and the direct sub departments go. They are moved and the department is deleted in one step.
                </p>
                <PickField
                  kind="department"
                  name="reassign_to"
                  label="Move them to"
                  required
                  value={target}
                  onChange={setTarget}
                  excludeIds={excluded}
                  placeholder="Select a department"
                  error={error}
                />
              </>
            )}
          </div>
        )}
        <div className="flex flex-wrap justify-end gap-2.5 border-t border-line pt-4">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Cancel
          </Button>
          {inUse && node ? (
            <Button data-testid="btn-deactivate-instead" onClick={() => onDeactivate(node)}>
              Deactivate instead
            </Button>
          ) : moves ? (
            <Button
              variant="danger"
              data-testid="btn-confirm"
              loading={del.isPending}
              onClick={() => (target ? run(target) : setError('Choose a department to move them to'))}
            >
              Move and delete
            </Button>
          ) : (
            <Button variant="danger" data-testid="btn-confirm" loading={del.isPending} onClick={() => run()}>
              Delete
            </Button>
          )}
        </div>
      </div>
    </Modal>
  );
}
