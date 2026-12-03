'use client';

import { useEffect, useId, useState } from 'react';
import { Button, Chip, PageHeader, useToast } from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { cn } from '@/lib/cn';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { CheckField, FormModal, TextField, apiErrors, type Errors } from '@/components/admin/ops/forms';
import { LookupDatalist } from '@/components/admin/ops/pickers';
import { useDepartments, useEntities } from '@/features/ops/lookups';
import {
  PROVIDERS,
  isBaseline,
  providerName,
  usePackMutations,
  usePacks,
  type Pack,
  type PackApp,
  type PackInput,
} from '@/features/integrations';
import { IntegrationsNav } from './IntegrationsNav';

function NewPackDialog({
  open,
  onClose,
  onCreated,
}: {
  open: boolean;
  onClose: () => void;
  onCreated: (p: Pack) => void;
}) {
  const { create } = usePackMutations();
  const toast = useToast();
  const dept = useDepartments();
  const ent = useEntities();
  const dl = useId();
  const el = useId();
  const [v, setV] = useState({ name: '', department: '', entity: '' });
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setV({ name: '', department: '', entity: '' });
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    if (!v.name.trim()) return setErrors({ name: 'Name the pack' });
    create.mutate(
      {
        name: v.name.trim(),
        department: v.department.trim(),
        entity: v.entity.trim(),
        grade: '',
        auto_assign: true,
        apps: [],
      },
      {
        onSuccess: (p) => {
          toast.success('Access pack created', v.name.trim());
          onCreated(p);
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setErrors(a.fields);
          setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="access-pack"
      title="New access pack"
      description="Choose who it applies to, then pick the apps."
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel="Create pack"
      loading={create.isPending}
      formError={formError}
    >
      <TextField
        name="name"
        label="Pack name"
        required
        value={v.name}
        onChange={(name) => setV({ ...v, name })}
        error={errors.name}
      />
      <TextField
        name="department"
        label="Applies to department"
        list={dl}
        autoComplete="off"
        value={v.department}
        onChange={(department) => setV({ ...v, department })}
        error={errors.department}
      />
      <LookupDatalist id={dl} items={dept.data} />
      <TextField
        name="entity"
        label="Limit to entity (optional)"
        list={el}
        autoComplete="off"
        value={v.entity}
        onChange={(entity) => setV({ ...v, entity })}
        error={errors.entity}
      />
      <LookupDatalist id={el} items={ent.data} />
    </FormModal>
  );
}

function Editor({ pack }: { pack: Pack }) {
  const { update } = usePackMutations();
  const toast = useToast();
  const dept = useDepartments();
  const ent = useEntities();
  const dl = useId();
  const el = useId();
  const init = (): PackInput => ({
    name: pack.name,
    department: pack.department ?? '',
    entity: pack.entity ?? '',
    grade: pack.grade ?? '',
    auto_assign: pack.auto_assign ?? true,
    apps: pack.apps,
  });
  const [v, setV] = useState<PackInput>(init);
  const [errors, setErrors] = useState<Errors>({});
  useEffect(() => {
    setV(init());
    setErrors({});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pack.id, pack.name, pack.apps]);

  const has = (id: string) => v.apps.find((a) => a.provider === id);
  function toggle(id: string, on: boolean) {
    setV({
      ...v,
      apps: on
        ? [...v.apps, { provider: id, grants: '', approval_required: false }]
        : v.apps.filter((a) => a.provider !== id),
    });
  }
  function patchApp(id: string, p: Partial<PackApp>) {
    setV({ ...v, apps: v.apps.map((a) => (a.provider === id ? { ...a, ...p } : a)) });
  }
  function save() {
    if (!v.name.trim()) return setErrors({ name: 'Name the pack' });
    update.mutate(
      { id: pack.id, b: { ...v, name: v.name.trim() } },
      {
        onSuccess: () => toast.success('Pack saved', v.name.trim()),
        onError: (e) => {
          const a = apiErrors(e);
          setErrors(a.fields);
          toast.error('Could not save the pack', a.form || Object.values(a.fields)[0]);
        },
      },
    );
  }
  return (
    <form
      data-testid="pack-editor"
      aria-label={`${pack.name} pack`}
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <TextField
        name="pack_name"
        label="Pack name"
        value={v.name}
        onChange={(name) => setV({ ...v, name })}
        error={errors.name}
      />
      <fieldset className="grid gap-3 sm:grid-cols-3">
        <legend className="mb-1 text-[13px] font-bold">Applied when</legend>
        <TextField
          name="rule_department"
          label="Department is"
          list={dl}
          autoComplete="off"
          value={v.department}
          onChange={(department) => setV({ ...v, department })}
        />
        <TextField
          name="rule_entity"
          label="Entity is"
          list={el}
          autoComplete="off"
          value={v.entity}
          onChange={(entity) => setV({ ...v, entity })}
        />
        <TextField
          name="rule_grade"
          label="Grade is"
          value={v.grade}
          onChange={(grade) => setV({ ...v, grade })}
        />
      </fieldset>
      <LookupDatalist id={dl} items={dept.data} />
      <LookupDatalist id={el} items={ent.data} />
      <CheckField
        name="auto_assign"
        label="Auto-assigned"
        description="Movers keep the old pack for 14 days."
        checked={v.auto_assign}
        onChange={(auto_assign) => setV({ ...v, auto_assign })}
      />
      <ul className="divide-y divide-line rounded-xl border border-line" aria-label="Apps in this pack">
        {PROVIDERS.map((p) => {
          const a = has(p.id);
          return (
            <li key={p.id} className="space-y-2 p-3">
              <CheckField
                name={`app_${p.id}`}
                label={<span className="font-bold">{p.name}</span>}
                checked={Boolean(a)}
                onChange={(on) => toggle(p.id, on)}
              />
              {a ? (
                <div className="grid gap-2 pl-7 sm:grid-cols-[1fr_auto] sm:items-end">
                  <TextField
                    name={`grants_${p.id}`}
                    label="Access granted"
                    value={a.grants ?? ''}
                    onChange={(grants) => patchApp(p.id, { grants })}
                    placeholder="Org unit, groups or role"
                  />
                  <CheckField
                    name={`approval_${p.id}`}
                    label="Needs approval"
                    checked={a.approval_required ?? false}
                    onChange={(approval_required) => patchApp(p.id, { approval_required })}
                  />
                </div>
              ) : null}
            </li>
          );
        })}
      </ul>
      <Can permission="integrations:manage">
        <Button type="submit" data-testid="btn-save-pack" loading={update.isPending}>
          Save changes
        </Button>
      </Can>
    </form>
  );
}

function Preview({ pack, baseline }: { pack: Pack; baseline: Pack | undefined }) {
  const base = baseline && baseline.id !== pack.id ? baseline.apps : [];
  const own = pack.apps;
  const approvals = [...base, ...own].filter((a) => a.approval_required);
  return (
    <aside
      aria-label="Preview for a new joiner"
      data-testid="pack-preview"
      className="space-y-3 rounded-xl border border-line bg-page p-4 text-sm"
    >
      <h3 className="text-[15px] font-extrabold">Preview for a new joiner</h3>
      <p className="text-xs text-muted">
        Someone matching{' '}
        {[
          pack.department && `department ${pack.department}`,
          pack.entity && `entity ${pack.entity}`,
          pack.grade && `grade ${pack.grade}`,
        ]
          .filter(Boolean)
          .join(', ') || 'this pack'}
        .
      </p>
      <ul className="space-y-2">
        <li className="flex items-center justify-between">
          <span>Baseline apps ({base.length})</span>
          <Chip kind="good">Auto</Chip>
        </li>
        <li className="flex items-center justify-between">
          <span>
            {pack.name} ({own.length})
          </span>
          <Chip kind="good">Auto</Chip>
        </li>
        {approvals.length > 0 ? (
          <li className="flex items-center justify-between">
            <span>{approvals.map((a) => providerName(a.provider)).join(', ')}</span>
            <Chip kind="warn">Needs approval</Chip>
          </li>
        ) : null}
      </ul>
    </aside>
  );
}

export function AccessPacksView() {
  const q = usePacks();
  const [selId, setSelId] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const columns: GridColumn<Pack>[] = [
    {
      key: 'name',
      header: 'Pack',
      cell: (p) => (
        <div>
          <p className="font-bold">{p.name}</p>
          <p className="text-xs text-muted">
            {p.people_count ?? 0} people · {p.apps.length} apps
          </p>
        </div>
      ),
    },
  ];
  return (
    <div data-testid="page-admin-integrations-access-packs" className="space-y-6">
      <PageHeader
        title="Access packs"
        description="Which accounts and permissions each role gets."
        actions={
          <Can permission="integrations:manage">
            <Button icon="plus" data-testid="btn-new-pack" onClick={() => setCreating(true)}>
              New pack
            </Button>
          </Can>
        }
      />
      <IntegrationsNav />
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'No access packs yet',
          description: 'Create a pack to decide which apps each role gets.',
          icon: 'link',
          action: (
            <Button data-testid="btn-new-pack-empty" onClick={() => setCreating(true)}>
              New pack
            </Button>
          ),
        }}
      >
        {(packs) => {
          const sel = packs.find((p) => p.id === selId) ?? packs[0];
          const baseline = packs.find(isBaseline);
          return (
            <div className={cn('grid gap-5 lg:grid-cols-[260px_minmax(0,1fr)_280px]')}>
              <div>
                <DataGrid
                  name="access-packs"
                  caption="Access packs. Select one to edit."
                  columns={columns}
                  rows={packs}
                  rowKey={(p) => p.id}
                  minWidth={220}
                  onRowClick={(p) => setSelId(p.id)}
                  rowLabel={(p) => `Edit ${p.name}`}
                  selectedKey={sel?.id ?? null}
                />
              </div>
              <section
                aria-label="Pack editor"
                className="min-w-0 rounded-card border border-line bg-white p-5 shadow-card"
              >
                {sel ? <Editor pack={sel} /> : null}
              </section>
              {sel ? <Preview pack={sel} baseline={baseline} /> : null}
            </div>
          );
        }}
      </QueryBoundary>
      <NewPackDialog open={creating} onClose={() => setCreating(false)} onCreated={(p) => setSelId(p.id)} />
    </div>
  );
}
