'use client';

import { useEffect, useState } from 'react';
import { Button, Checkbox, Chip, EmptyState, ErrorState, SkeletonRows, Table, TBody, Td, Th, THead, Tr, useToast } from '@/components/ui';
import { useAdminUsers, useRoles, useSetUserRoles, useUserAction } from '@/features/settings/hooks';
import type { AdminUser } from '@/features/settings/schemas';
import { useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDateTime } from '@/lib/format';
import { ConfirmDialog, FilterSelect, FormDialog, SearchBox, CanSettings } from '../people/form';
import { StatusChip } from '../people/status';

const STATUS = [
  { value: 'active', label: 'Active' },
  { value: 'invited', label: 'Invited' },
  { value: 'disabled', label: 'Disabled' },
];

export function UsersTab() {
  const toast = useToast();
  const { session } = useSession();
  const [q, setQ] = useState('');
  const [dq, setDq] = useState('');
  const [status, setStatus] = useState('');
  const [role, setRole] = useState('');
  useEffect(() => {
    const t = setTimeout(() => setDq(q), 300);
    return () => clearTimeout(t);
  }, [q]);
  const users = useAdminUsers({ q: dq, status, role });
  const roles = useRoles();
  const act = useUserAction();
  const [confirm, setConfirm] = useState<{ user: AdminUser; action: 'lock' | 'reset-mfa' } | null>(null);
  const [assign, setAssign] = useState<AdminUser | null>(null);

  const run = (u: AdminUser, action: 'lock' | 'unlock' | 'reset-mfa' | 'resend-invite', ok: string, done?: () => void) =>
    act.mutate(
      { id: u.id, action },
      {
        onSuccess: () => {
          toast.success(ok, u.email);
          done?.();
        },
        onError: (e) => toast.error('Action failed', errorMessage(e)),
      },
    );

  const rows = users.data?.data ?? [];
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <SearchBox name="users" value={q} onChange={setQ} placeholder="Search name or email" />
        <FilterSelect name="user-status" label="Status" value={status} onChange={setStatus} options={STATUS} allLabel="All statuses" />
        <FilterSelect name="user-role" label="Role" value={role} onChange={setRole} options={(roles.data ?? []).map((r) => ({ value: r.key, label: r.name }))} allLabel="All roles" />
      </div>
      <div data-testid="list-users">
        {users.isLoading ? (
          <SkeletonRows rows={6} />
        ) : users.isError ? (
          <ErrorState message={errorMessage(users.error)} {...(isApiError(users.error) && users.error.requestId ? { requestId: users.error.requestId } : {})} onRetry={() => void users.refetch()} />
        ) : rows.length === 0 ? (
          <EmptyState icon="user" title="No login accounts match" />
        ) : (
          <Table caption="Login accounts" minWidth={820}>
            <THead>
              <Tr>
                <Th>User</Th>
                <Th>Roles</Th>
                <Th>Status</Th>
                <Th>MFA</Th>
                <Th>Last sign in</Th>
                <Th>
                  <span className="sr-only">Actions</span>
                </Th>
              </Tr>
            </THead>
            <TBody>
              {rows.map((u) => {
                const self = u.id === session?.user.id;
                return (
                  <Tr key={u.id} data-testid="row-users">
                    <Td>
                      <span className="font-bold">{u.name}</span>
                      <span className="block text-xs text-muted">{u.email}</span>
                    </Td>
                    <Td>
                      <span className="flex flex-wrap gap-1">
                        {u.roles.filter((r) => r !== 'employee').map((r) => (
                          <Chip key={r} kind="info">
                            {r}
                          </Chip>
                        ))}
                      </span>
                    </Td>
                    <Td>
                      <StatusChip thing="user" kind={u.locked ? 'bad' : u.status === 'active' ? 'good' : 'neutral'} label={u.locked ? 'Locked' : u.status.replace(/^./, (c) => c.toUpperCase())} />
                    </Td>
                    <Td>{u.mfa_enabled ? 'Enrolled' : 'Not enrolled'}</Td>
                    <Td>{u.last_login_at ? formatDateTime(u.last_login_at) : 'Never'}</Td>
                    <Td align="right">
                      <CanSettings>
                        <span className="inline-flex flex-wrap justify-end gap-1.5">
                          {!self ? (
                            <Button size="sm" variant="ghost" data-testid="btn-roles" aria-label={`Change roles for ${u.name}`} onClick={() => setAssign(u)}>
                              Roles
                            </Button>
                          ) : null}
                          {u.status === 'invited' ? (
                            <Button size="sm" variant="ghost" data-testid="btn-resend-invite" onClick={() => run(u, 'resend-invite', 'Invitation sent')}>
                              Resend invite
                            </Button>
                          ) : null}
                          {!self && u.mfa_enabled ? (
                            <Button size="sm" variant="ghost" data-testid="btn-reset-mfa" aria-label={`Reset MFA for ${u.name}`} onClick={() => setConfirm({ user: u, action: 'reset-mfa' })}>
                              Reset MFA
                            </Button>
                          ) : null}
                          {!self ? (
                            u.locked ? (
                              <Button size="sm" variant="outline" data-testid="btn-unlock" aria-label={`Unlock ${u.name}`} onClick={() => run(u, 'unlock', 'Account unlocked')}>
                                Unlock
                              </Button>
                            ) : (
                              <Button size="sm" variant="danger" data-testid="btn-lock" aria-label={`Lock ${u.name}`} onClick={() => setConfirm({ user: u, action: 'lock' })}>
                                Lock
                              </Button>
                            )
                          ) : null}
                        </span>
                      </CanSettings>
                    </Td>
                  </Tr>
                );
              })}
            </TBody>
          </Table>
        )}
      </div>
      <ConfirmDialog
        open={confirm !== null}
        onClose={() => setConfirm(null)}
        title={confirm?.action === 'lock' ? 'Lock this account?' : 'Reset multi-factor authentication?'}
        description={
          confirm
            ? confirm.action === 'lock'
              ? `${confirm.user.email} is signed out everywhere and cannot sign in until unlocked.`
              : `${confirm.user.email} must enrol an authenticator again at next sign in.`
            : undefined
        }
        confirmLabel={confirm?.action === 'lock' ? 'Lock account' : 'Reset MFA'}
        danger
        loading={act.isPending}
        onConfirm={() => {
          if (!confirm) return;
          run(confirm.user, confirm.action, confirm.action === 'lock' ? 'Account locked' : 'MFA reset', () => setConfirm(null));
        }}
      />
      <AssignRoles user={assign} onClose={() => setAssign(null)} />
    </div>
  );
}

function AssignRoles({ user, onClose }: { user: AdminUser | null; onClose: () => void }) {
  const toast = useToast();
  const roles = useRoles();
  const save = useSetUserRoles();
  const [sel, setSel] = useState<Set<string>>(new Set());
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    if (user) {
      setSel(new Set(user.roles.filter((r) => r !== 'employee')));
      setErr(null);
    }
  }, [user]);
  return (
    <FormDialog
      name="user-roles"
      open={user !== null}
      onClose={onClose}
      title={user ? `Roles for ${user.name}` : 'Roles'}
      description="Everyone keeps the Employee role."
      submitLabel="Save roles"
      loading={save.isPending}
      formError={err}
      onSubmit={() => {
        if (!user) return;
        save.mutate(
          { id: user.id, roles: [...sel] },
          {
            onSuccess: () => {
              toast.success('Roles updated', user.email);
              onClose();
            },
            onError: (e) => setErr(errorMessage(e)),
          },
        );
      }}
    >
      <div className="flex flex-col gap-3">
        {(roles.data ?? []).filter((r) => r.key !== 'employee').map((r) => (
          <Checkbox
            key={r.id}
            data-testid={`role-${r.key}`}
            label={r.name}
            description={r.description ?? undefined}
            checked={sel.has(r.key)}
            onChange={() =>
              setSel((s) => {
                const n = new Set(s);
                if (n.has(r.key)) n.delete(r.key);
                else n.add(r.key);
                return n;
              })
            }
          />
        ))}
      </div>
    </FormDialog>
  );
}
