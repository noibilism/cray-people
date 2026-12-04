'use client';

import { useEffect, useState } from 'react';
import { useToast } from '@/components/ui';
import { useCreatePerson } from '@/features/people/hooks';
import { newPersonSchema } from '@/features/people/schemas';
import { isApiError, errorMessage } from '@/lib/errors';
import { FormDialog, PickField, TextField } from './form';

const empty = { first_name: '', last_name: '', email: '', entity: '', country: '', pay_currency: '', job_title: '', department: '', start_date: '' };

export function PersonDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const [v, setV] = useState(empty);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const create = useCreatePerson();

  useEffect(() => {
    if (open) {
      setV(empty);
      setErrors({});
      setFormError(null);
    }
  }, [open]);
  const set = (k: keyof typeof empty) => (val: string) => setV((s) => ({ ...s, [k]: val }));

  const submit = () => {
    setFormError(null);
    const parsed = newPersonSchema.safeParse({ ...v, entity_id: v.entity });
    if (!parsed.success) {
      const e: Record<string, string> = {};
      for (const i of parsed.error.issues) {
        const k = String(i.path[0]);
        e[k === 'entity_id' ? 'entity' : k] ??= i.message;
      }
      setErrors(e);
      return;
    }
    setErrors({});
    const body: Record<string, unknown> = { first_name: parsed.data.first_name, last_name: parsed.data.last_name, email: parsed.data.email };
    if (v.entity) body.entity_id = v.entity;
    if (v.country) body.country = v.country;
    if (v.pay_currency) body.pay_currency = v.pay_currency;
    if (v.job_title.trim()) body.job_title = v.job_title.trim();
    if (v.department) body.department_id = v.department;
    if (v.start_date) body.start_date = v.start_date;
    create.mutate(body, {
      onSuccess: () => {
        toast.success('Employee added', `${parsed.data.first_name} ${parsed.data.last_name} was created.`);
        onClose();
      },
      onError: (e) => {
        if (isApiError(e) && e.isValidation) {
          const fe = e.fieldErrors;
          const mapped: Record<string, string> = {};
          for (const [k, msg] of Object.entries(fe)) mapped[k === 'entity_id' ? 'entity' : k === 'department_id' ? 'department' : k] = msg;
          setErrors(mapped);
          if (Object.keys(mapped).length === 0) setFormError(e.display);
        } else if (isApiError(e) && e.code === 'conflict') {
          setErrors({ email: e.message });
        } else {
          setFormError(errorMessage(e));
        }
      },
    });
  };

  return (
    <FormDialog
      name="person"
      open={open}
      onClose={onClose}
      title="Add employee"
      description="Creates the record and starts onboarding."
      submitLabel="Add employee"
      loading={create.isPending}
      formError={formError}
      onSubmit={submit}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="first_name" label="First name" required value={v.first_name} onChange={set('first_name')} error={errors.first_name} autoComplete="off" />
        <TextField name="last_name" label="Last name" required value={v.last_name} onChange={set('last_name')} error={errors.last_name} autoComplete="off" />
      </div>
      <TextField name="email" label="Work email" type="email" required value={v.email} onChange={set('email')} error={errors.email} autoComplete="off" />
      <PickField kind="entity" name="entity" label="Entity" value={v.entity} onChange={set('entity')} error={errors.entity} placeholder="Select an entity" />
      <div className="grid gap-4 sm:grid-cols-2">
        <PickField kind="country" name="country" label="Work country" value={v.country} onChange={set('country')} error={errors.country} hint="Leave empty to use the entity's country." />
        <PickField kind="currency" name="pay_currency" label="Pay currency" value={v.pay_currency} onChange={set('pay_currency')} error={errors.pay_currency} hint="Leave empty to use the entity's currency." />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="job_title" label="Job title" value={v.job_title} onChange={set('job_title')} error={errors.job_title} />
        <PickField kind="department" name="department" label="Department" value={v.department} onChange={set('department')} error={errors.department ?? errors.department_id} placeholder="Select a department" />
      </div>
      <TextField name="start_date" label="Start date" type="date" value={v.start_date} onChange={set('start_date')} error={errors.start_date} />
    </FormDialog>
  );
}
