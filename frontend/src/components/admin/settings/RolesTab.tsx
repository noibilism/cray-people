'use client';

import { useEffect, useMemo, useState } from 'react';
import { Button, Checkbox, Chip, EmptyState, ErrorState, SkeletonRows, Table, TBody, Td, Th, THead, Tr, useToast } from '@/components/ui';
import { usePermissionCatalogue, useRoles, useSaveRole } from '@/features/settings/hooks';
import { roleKeyFrom, type Permission, type Role } from '@/features/settings/schemas';
import { useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { FormDialog, TextAreaField, TextField, CanSettings } from '../people/form';

export function RolesTab() {
  const roles = useRoles();
  const [editing, setEditing] = useState<Role | 'new' | null>(null);
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-muted">System roles are read only. Create a custom role to grant a specific set of permissions.</p>
        <CanSettings>
          <Button icon="plus" data-testid="btn-new-role" onClick={() => setEditing('new')}>
            New role
          </Button>
        </CanSettings>
      </div>
      <div data-testid="list-roles">
        {roles.isLoading ? (
          <SkeletonRows rows={5} />
        ) : roles.isError ? (
          <ErrorState message={errorMessage(roles.error)} {...(isApiError(roles.error) && roles.error.requestId ? { requestId: roles.error.requestId } : {})} onRetry={() => void roles.refetch()} />
        ) : (roles.data ?? []).length === 0 ? (
          <EmptyState icon="shield" title="No roles" />
        ) : (
          <Table caption="Roles" minWidth={640}>
            <THead>
              <Tr>
                <Th>Role</Th>
                <Th>Type</Th>
                <Th align="right">Permissions</Th>
                <Th align="right">People</Th>
                <Th>
                  <span className="sr-only">Actions</span>
                </Th>
              </Tr>
            </THead>
            <TBody>
              {(roles.data ?? []).map((r) => (
                <Tr key={r.id} data-testid="row-roles">
                  <Td>
                    <span className="font-bold">{r.name}</span>
                    <span className="block text-xs text-muted">{r.description || r.key}</span>
                  </Td>
                  <Td>
                    <Chip kind={r.system ? 'navy' : 'info'}>{r.system ? 'System' : 'Custom'}</Chip>
                  </Td>
                  <Td align="right">{r.permissions.length}</Td>
                  <Td align="right">{r.user_count}</Td>
                  <Td align="right">
                    <Button size="sm" variant="ghost" data-testid="btn-edit" aria-label={`${r.system ? 'View' : 'Edit'} ${r.name}`} onClick={() => setEditing(r)}>
                      {r.system ? 'View' : 'Edit'}
                    </Button>
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
      </div>
      <RoleDialog editing={editing} onClose={() => setEditing(null)} />
    </div>
  );
}

function RoleDialog({ editing, onClose }: { editing: Role | 'new' | null; onClose: () => void }) {
  const toast = useToast();
  const { can, canAny } = useSession();
  const cat = usePermissionCatalogue();
  const save = useSaveRole();
  const role = editing && editing !== 'new' ? editing : null;
  const readOnly = Boolean(role?.system) || !canAny(['settings', 'settings:manage']);
  const [name, setName] = useState('');
  const [key, setKey] = useState('');
  const [keyTouched, setKeyTouched] = useState(false);
  const [desc, setDesc] = useState('');
  const [perms, setPerms] = useState<Set<string>>(new Set());
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    if (!editing) return;
    setName(role?.name ?? '');
    setKey(role?.key ?? '');
    setKeyTouched(false);
    setDesc(role?.description ?? '');
    setPerms(new Set(role?.permissions ?? []));
    setErrors({});
    setFormError(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editing]);

  const catalogue = cat.data;
  const groups = useMemo(() => {
    const m = new Map<string, Permission[]>();
    for (const p of catalogue ?? []) {
      if (p.admin === false) continue;
      m.set(p.module, [...(m.get(p.module) ?? []), p]);
    }
    return [...m.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [catalogue]);

  const toggle = (k: string) =>
    setPerms((s) => {
      const n = new Set(s);
      if (n.has(k)) n.delete(k);
      else n.add(k);
      return n;
    });

  const submit = () => {
    if (readOnly) return onClose();
    const e: Record<string, string> = {};
    if (!name.trim()) e.name = 'Role name is required';
    const k = role?.key ?? (key || roleKeyFrom(name));
    if (!role && !/^[a-z][a-z0-9_]{1,40}$/.test(k)) e.key = 'Lowercase letters, digits and underscores, starting with a letter';
    setErrors(e);
    if (Object.keys(e).length) return;
    const body = { name: name.trim(), description: desc.trim(), permissions: [...perms], ...(role ? {} : { key: k }) };
    save.mutate(
      { id: role?.id, body },
      {
        onSuccess: () => {
          toast.success(role ? 'Role updated' : 'Role created', name.trim());
          onClose();
        },
        onError: (err) => {
          if (isApiError(err) && err.isValidation && Object.keys(err.fieldErrors).length) setErrors(err.fieldErrors);
          else if (isApiError(err) && err.code === 'conflict') setErrors({ key: err.message });
          else setFormError(errorMessage(err));
        },
      },
    );
  };

  return (
    <FormDialog
      name="role"
      open={editing !== null}
      onClose={onClose}
      title={role ? (role.system ? `${role.name} (system role)` : `Edit ${role.name}`) : 'New role'}
      description={readOnly ? 'This role cannot be changed.' : 'You can only grant permissions you hold yourself.'}
      submitLabel={readOnly ? 'Close' : role ? 'Save role' : 'Create role'}
      loading={save.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <TextField
        name="name"
        label="Role name"
        required
        value={name}
        disabled={readOnly}
        onChange={(v) => {
          setName(v);
          if (!keyTouched && !role) setKey(roleKeyFrom(v));
        }}
        error={errors.name}
      />
      {!role ? (
        <TextField name="key" label="Key" value={key} onChange={(v) => { setKey(v); setKeyTouched(true); }} error={errors.key} hint="Used in the API, cannot be changed later." />
      ) : null}
      <TextAreaField name="description" label="Description" value={desc} onChange={setDesc} error={errors.description} />
      <fieldset className="flex flex-col gap-3">
        <legend className="mb-1 text-[13px] font-bold">Permissions ({perms.size})</legend>
        {errors.permissions ? (
          <p role="alert" data-testid="error-permissions" className="text-xs font-semibold text-bad">
            {errors.permissions}
          </p>
        ) : null}
        {cat.isLoading ? <SkeletonRows rows={3} /> : null}
        {cat.isError ? <p className="text-sm text-bad">Could not load the permission list.</p> : null}
        <div className="max-h-72 space-y-4 overflow-y-auto rounded-xl border border-line p-3">
          {groups.map(([module, items]) => (
            <div key={module}>
              <p className="mb-1.5 text-xs font-extrabold uppercase tracking-wide text-muted">{module}</p>
              <div className="grid gap-2 sm:grid-cols-2">
                {items.map((p) => (
                  <Checkbox
                    key={p.key}
                    data-testid={`perm-${p.key}`}
                    label={p.key}
                    description={p.description ?? undefined}
                    checked={perms.has(p.key)}
                    disabled={readOnly || (!can(p.key) && !perms.has(p.key))}
                    onChange={() => toggle(p.key)}
                  />
                ))}
              </div>
            </div>
          ))}
        </div>
      </fieldset>
    </FormDialog>
  );
}
