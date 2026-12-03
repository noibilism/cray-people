'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { Input } from '@/components/ui/Form';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useSession } from '@/lib/auth/context';
import { useAddCategory, useExpenseCategories } from '@/features/admin-expenses/hooks';
import { splitApiError } from '@/features/workflow/util';
import { FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { QueryState } from '@/components/admin/workflow/QueryState';

export function CategoriesPanel() {
  const q = useExpenseCategories();
  const add = useAddCategory();
  const { can } = useSession();
  const rows = q.data?.data ?? [];
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ name: '', code: '', gl_code: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);

  const submit = async () => {
    const errs: Record<string, string> = {};
    if (!f.name.trim()) errs.name = 'Name is required';
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length) return;
    try {
      await add.mutateAsync({
        name: f.name.trim(),
        code: f.code.trim() || undefined,
        gl_code: f.gl_code.trim() || undefined,
      });
      setOpen(false);
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };

  return (
    <Panel
      title="Categories"
      description="What employees can claim, and the ledger code each one posts to."
      actions={
        can('expenses:policy') ? (
          <Button
            size="sm"
            icon="plus"
            data-testid="btn-add-category"
            onClick={() => {
              setF({ name: '', code: '', gl_code: '' });
              setErrors({});
              setFormError(null);
              setOpen(true);
            }}
          >
            Add category
          </Button>
        ) : null
      }
    >
      <QueryState query={q} isEmpty={rows.length === 0} empty={{ title: 'No categories yet' }}>
        <div data-testid="list-categories">
          <Table caption="Expense categories" minWidth={480}>
            <THead>
              <tr>
                <Th>Name</Th>
                <Th>Code</Th>
                <Th>Ledger code</Th>
                <Th>Status</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((c) => (
                <Tr key={c.id} data-testid="row-categories">
                  <Td className="font-bold">{c.name}</Td>
                  <Td>{c.code ?? '-'}</Td>
                  <Td>{c.gl_code ?? '-'}</Td>
                  <Td>
                    <Chip kind={c.active === false ? 'neutral' : 'good'}>
                      {c.active === false ? 'Inactive' : 'Active'}
                    </Chip>
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        </div>
      </QueryState>
      <FormDialog
        open={open}
        onClose={() => setOpen(false)}
        testid="category"
        title="Add category"
        loading={add.isPending}
        error={formError}
        onSubmit={submit}
      >
        <FormField name="name" label="Name" required error={errors.name}>
          <Input
            data-testid="field-name"
            value={f.name}
            onChange={(e) => setF({ ...f, name: e.target.value })}
          />
        </FormField>
        <FormField name="code" label="Code" error={errors.code}>
          <Input
            data-testid="field-code"
            value={f.code}
            onChange={(e) => setF({ ...f, code: e.target.value })}
          />
        </FormField>
        <FormField name="gl_code" label="Ledger code" error={errors.gl_code}>
          <Input
            data-testid="field-gl_code"
            value={f.gl_code}
            onChange={(e) => setF({ ...f, gl_code: e.target.value })}
          />
        </FormField>
      </FormDialog>
    </Panel>
  );
}
