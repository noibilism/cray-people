'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Card, PageHeader } from '@/components/ui/Card';
import { Chip } from '@/components/ui/Chip';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Checkbox, Field, Input } from '@/components/ui/Form';
import { Drawer } from '@/components/ui/Modal';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useToast } from '@/components/ui/Toast';
import { errorMessage } from '@/lib/errors';
import { formatMoney, formatNumber } from '@/lib/format';
import { usePlans, useSavePlan } from '@/lib/platform/queries';
import { PLATFORM_MODULES, type Plan } from '@/lib/schemas';

const blank = {
  code: '',
  name: '',
  price: '',
  currency: 'USD',
  max_employees: '',
  max_entities: '',
  storage_gb: '',
  modules: PLATFORM_MODULES.map((m) => m.key) as string[],
  active: true,
};

export function PlansView() {
  const q = usePlans();
  const save = useSavePlan();
  const toast = useToast();
  const [editing, setEditing] = useState<Plan | 'new' | null>(null);
  const [f, setF] = useState(blank);

  const open = (p: Plan | 'new') => {
    setEditing(p);
    setF(
      p === 'new'
        ? blank
        : {
            code: p.code,
            name: p.name,
            price: p.price_minor != null ? String(p.price_minor / 100) : '',
            currency: p.currency ?? 'USD',
            max_employees: String(p.max_employees ?? ''),
            max_entities: String(p.max_entities ?? ''),
            storage_gb: String(p.storage_gb ?? ''),
            modules: p.modules,
            active: p.active,
          },
    );
  };
  const intOrEmpty = (s: string) => s === '' || /^\d+$/.test(s);
  const valid =
    f.code.trim() &&
    f.name.trim() &&
    [f.max_employees, f.max_entities, f.storage_gb].every(intOrEmpty) &&
    (f.price === '' || /^\d+(\.\d{1,2})?$/.test(f.price));

  const rows = q.data?.data ?? [];
  return (
    <div className="space-y-5">
      <PageHeader
        title="Plans"
        description="Commercial plans and the limits each one grants."
        actions={
          <Button icon="plus" onClick={() => open('new')}>
            New plan
          </Button>
        }
      />
      {q.isLoading ? (
        <SkeletonRows rows={4} />
      ) : q.isError ? (
        <Card>
          <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
        </Card>
      ) : rows.length === 0 ? (
        <Card>
          <EmptyState
            icon="card"
            title="No plans yet"
            action={<Button onClick={() => open('new')}>Create a plan</Button>}
          />
        </Card>
      ) : (
        <Table caption="Plans" minWidth={760}>
          <THead>
            <tr>
              <Th>Plan</Th>
              <Th align="right">Price / month</Th>
              <Th align="right">Employees</Th>
              <Th align="right">Entities</Th>
              <Th align="right">Tenants</Th>
              <Th>Status</Th>
              <Th>
                <span className="sr-only">Actions</span>
              </Th>
            </tr>
          </THead>
          <TBody>
            {rows.map((p) => (
              <Tr key={p.id}>
                <Td>
                  <span className="block font-bold">{p.name}</span>
                  <span className="font-mono text-xs text-muted">{p.code}</span>
                </Td>
                <Td align="right">
                  {p.price_minor != null && p.currency
                    ? formatMoney(p.price_minor, p.currency, { compact: true })
                    : 'Custom'}
                </Td>
                <Td align="right">{p.max_employees ? formatNumber(p.max_employees) : 'Unlimited'}</Td>
                <Td align="right">{p.max_entities ?? 'Unlimited'}</Td>
                <Td align="right">{p.tenants ?? 0}</Td>
                <Td>
                  <Chip kind={p.active ? 'good' : 'neutral'}>{p.active ? 'Active' : 'Retired'}</Chip>
                </Td>
                <Td align="right">
                  <Button variant="ghost" size="sm" onClick={() => open(p)}>
                    Edit
                  </Button>
                </Td>
              </Tr>
            ))}
          </TBody>
        </Table>
      )}
      <Drawer
        open={editing !== null}
        onClose={() => setEditing(null)}
        title={editing === 'new' ? 'New plan' : 'Edit plan'}
        footer={
          <>
            <Button variant="outline" onClick={() => setEditing(null)}>
              Cancel
            </Button>
            <Button
              loading={save.isPending}
              disabled={!valid}
              onClick={() =>
                save.mutate(
                  {
                    ...(editing && editing !== 'new' ? { id: editing.id } : {}),
                    code: f.code.trim(),
                    name: f.name.trim(),
                    price_minor: f.price ? Math.round(Number(f.price) * 100) : null,
                    currency: f.currency,
                    max_employees: f.max_employees ? Number(f.max_employees) : null,
                    max_entities: f.max_entities ? Number(f.max_entities) : null,
                    storage_gb: f.storage_gb ? Number(f.storage_gb) : null,
                    modules: f.modules,
                    active: f.active,
                  },
                  {
                    onSuccess: () => {
                      toast.success('Plan saved');
                      setEditing(null);
                    },
                    onError: (e) => toast.error('Could not save plan', errorMessage(e)),
                  },
                )
              }
            >
              Save plan
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label="Name" required>
            <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
          </Field>
          <Field label="Code" required hint="Stable identifier, for example growth">
            <Input
              value={f.code}
              onChange={(e) => setF({ ...f, code: e.target.value.toLowerCase() })}
              className="font-mono"
              disabled={editing !== 'new'}
            />
          </Field>
          <div className="grid grid-cols-2 gap-4">
            <Field label="Price per month">
              <Input
                inputMode="decimal"
                value={f.price}
                onChange={(e) => setF({ ...f, price: e.target.value })}
              />
            </Field>
            <Field label="Currency">
              <Input
                value={f.currency}
                maxLength={3}
                onChange={(e) => setF({ ...f, currency: e.target.value.toUpperCase() })}
              />
            </Field>
            <Field label="Max employees">
              <Input
                inputMode="numeric"
                value={f.max_employees}
                onChange={(e) => setF({ ...f, max_employees: e.target.value })}
              />
            </Field>
            <Field label="Max entities">
              <Input
                inputMode="numeric"
                value={f.max_entities}
                onChange={(e) => setF({ ...f, max_entities: e.target.value })}
              />
            </Field>
            <Field label="Storage (GB)">
              <Input
                inputMode="numeric"
                value={f.storage_gb}
                onChange={(e) => setF({ ...f, storage_gb: e.target.value })}
              />
            </Field>
          </div>
          <fieldset>
            <legend className="mb-2 text-[13px] font-bold">Modules included</legend>
            <div className="grid gap-2.5 sm:grid-cols-2">
              {PLATFORM_MODULES.map((m) => (
                <Checkbox
                  key={m.key}
                  label={m.label}
                  checked={f.modules.includes(m.key)}
                  onChange={(e) =>
                    setF({
                      ...f,
                      modules: e.target.checked
                        ? [...f.modules, m.key]
                        : f.modules.filter((x) => x !== m.key),
                    })
                  }
                />
              ))}
            </div>
          </fieldset>
          <Checkbox
            label="Plan is active (can be assigned to new tenants)"
            checked={f.active}
            onChange={(e) => setF({ ...f, active: e.target.checked })}
          />
        </div>
      </Drawer>
    </div>
  );
}
