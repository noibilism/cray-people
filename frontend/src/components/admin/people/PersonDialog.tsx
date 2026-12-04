'use client';

import { useEffect, useState } from 'react';
import { useToast } from '@/components/ui';
import { PayLinesEditor } from '@/components/admin/payroll/PayLinesEditor';
import { putEmployeePay, useComponents, useResolvedPay } from '@/features/admin-payroll/hooks';
import { bodyFromPayLines, defaultDrafts, draftsFromLines, linesFromDrafts, sameLines, type Draft } from '@/features/admin-payroll/lines';
import { useCreatePerson } from '@/features/people/hooks';
import { newPersonSchema } from '@/features/people/schemas';
import { useSession } from '@/lib/auth/context';
import { isApiError, errorMessage } from '@/lib/errors';
import { FormDialog, PickField, TextField } from './form';

const empty = { first_name: '', last_name: '', email: '', entity: '', country: '', pay_currency: '', job_title: '', department: '', grade: '', start_date: '' };

export function PersonDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const [v, setV] = useState(empty);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const create = useCreatePerson();
  const { can } = useSession();
  const canSetPay = can('payroll:run');
  // pay for the chosen level and department; the admin can accept it or type another amount
  const resolved = useResolvedPay({ entity_id: v.entity, grade_id: v.grade, department_id: v.department }, canSetPay);
  const suggested = resolved.data?.found ? (resolved.data.gross_minor ?? null) : null;
  const payCurrency = resolved.data?.currency?.trim() || v.pay_currency || '';
  const allComps = useComponents('active', canSetPay);
  const comps = (allComps.data ?? []).filter((c) => !c.entity_id || c.entity_id === v.entity);
  const suggestedLines = resolved.data?.found ? (resolved.data.scale?.lines ?? []) : [];
  // null until the admin edits: the lines then follow the pay structure for the chosen level and department
  const [edited, setEdited] = useState<Draft[] | null>(null);
  const [lineErrors, setLineErrors] = useState<Record<string, string>>({});
  const [linesError, setLinesError] = useState<string | null>(null);
  const shown = edited ?? (suggestedLines.length > 0 ? draftsFromLines(suggestedLines, comps, payCurrency || 'USD') : defaultDrafts(comps, payCurrency || 'USD'));

  useEffect(() => {
    if (open) {
      setV(empty);
      setErrors({});
      setFormError(null);
      setEdited(null);
      setLineErrors({});
      setLinesError(null);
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
    if (v.grade) body.grade_id = v.grade;
    if (v.start_date) body.start_date = v.start_date;
    // pay edited by hand that differs from the pay structure; the structure's own pay is filled in on hire
    let typed: ReturnType<typeof linesFromDrafts>['lines'] | null = null;
    if (canSetPay && edited !== null) {
      const basicBlank = edited.every((d) => !d.value.trim() || d.value.trim() === '0');
      if (!basicBlank) {
        const pl = linesFromDrafts(edited, comps, payCurrency || 'USD');
        setLineErrors(pl.errors);
        setLinesError(pl.error);
        if (Object.keys(pl.errors).length > 0 || pl.error) return;
        if (!(suggestedLines.length > 0 && sameLines(pl.lines, bodyFromPayLines(suggestedLines)))) typed = pl.lines;
      }
    }
    create.mutate(body, {
      onSuccess: async (created) => {
        const name = `${parsed.data.first_name} ${parsed.data.last_name}`;
        const id = (created as { id?: string } | undefined)?.id;
        if (typed !== null && id) {
          try {
            await putEmployeePay(id, { lines: typed });
          } catch (e) {
            toast.error('Employee added, pay not saved', `${errorMessage(e)} Set it from the Pay tab.`);
            onClose();
            return;
          }
        }
        toast.success('Employee added', `${name} was created.`);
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
      <PickField kind="grade" name="grade" label="Level" value={v.grade} onChange={set('grade')} error={errors.grade ?? errors.grade_id} placeholder="Select a level" />
      <TextField name="start_date" label="Start date" type="date" value={v.start_date} onChange={set('start_date')} error={errors.start_date} />
      {canSetPay && comps.length > 0 ? (
        <div className="flex flex-col gap-2" data-testid="onboarding-pay">
          <p className="text-[13px] font-bold">Pay</p>
          <p className="text-[13px] text-muted" data-testid="pay-hint">
            {suggested !== null
              ? 'Filled from the pay structure for this level and department. Change any part to override it.'
              : v.entity && v.grade
                ? 'No pay structure matches this level and department. Enter the pay, or leave it empty and set it later.'
                : 'Choose the entity, level and department to fill this from the pay structure, or enter it.'}
          </p>
          <PayLinesEditor components={comps} drafts={shown} onChange={setEdited} currency={payCurrency || 'USD'} errors={lineErrors} error={linesError} />
        </div>
      ) : null}
    </FormDialog>
  );
}
