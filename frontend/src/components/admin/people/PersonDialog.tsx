'use client';

import { useEffect, useState } from 'react';
import { useToast } from '@/components/ui';
import { PayLinesEditor } from '@/components/admin/payroll/PayLinesEditor';
import { putEmployeePay, useComponents, useResolvedPay } from '@/features/admin-payroll/hooks';
import { bodyFromPayLines, defaultDrafts, draftsFromLines, linesFromDrafts, sameLines, type Draft } from '@/features/admin-payroll/lines';
import { saveProfileNow, useCreatePerson, useSuggestWorkEmail } from '@/features/people/hooks';
import { newPersonNoEmailSchema, newPersonSchema } from '@/features/people/schemas';
import { useSession } from '@/lib/auth/context';
import { isApiError, errorMessage } from '@/lib/errors';
import { FormDialog, PickField, SelectField, TextField } from './form';
import { BLOOD_GROUPS, GENDERS, GENOTYPES, MARITAL } from './bioOptions';

const empty = { first_name: '', last_name: '', email: '', entity: '', country: '', pay_currency: '', job_title: '', department: '', grade: '', start_date: '', gender: '', marital_status: '', date_of_birth: '', blood_group: '', genotype: '' };

export function PersonDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const [v, setV] = useState(empty);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const create = useCreatePerson();
  const suggest = useSuggestWorkEmail();
  const resetSuggest = suggest.reset;
  // 'have': the address is typed (already set up in Google Workspace). 'create': the system makes the mailbox.
  const [mailMode, setMailMode] = useState<'have' | 'create'>('have');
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
      setMailMode('have');
      resetSuggest();
      setErrors({});
      setFormError(null);
      setEdited(null);
      setLineErrors({});
      setLinesError(null);
    }
  }, [open, resetSuggest]);
  const set = (k: keyof typeof empty) => (val: string) => setV((s) => ({ ...s, [k]: val }));

  const submit = () => {
    setFormError(null);
    const parsed =
      mailMode === 'create'
        ? newPersonNoEmailSchema.safeParse({ ...v, entity_id: v.entity })
        : newPersonSchema.safeParse({ ...v, entity_id: v.entity });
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
    const body: Record<string, unknown> = { first_name: parsed.data.first_name, last_name: parsed.data.last_name };
    if (mailMode === 'create') {
      body.create_work_email = true;
      if (v.email.trim()) body.email = v.email.trim();
    } else {
      body.email = v.email.trim().toLowerCase();
    }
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
        const bio: Record<string, unknown> = {};
        for (const k of ['gender', 'marital_status', 'date_of_birth', 'blood_group', 'genotype'] as const) if (v[k]) bio[k] = v[k];
        if (id && Object.keys(bio).length > 0) {
          try {
            await saveProfileNow(id, bio);
          } catch (e) {
            toast.error('Employee added, personal details not saved', `${errorMessage(e)} Add them from the person's Overview tab.`);
            onClose();
            return;
          }
        }
        const incomplete = (created as { incomplete_steps?: string[] } | undefined)?.incomplete_steps ?? [];
        if (incomplete.length > 0) {
          toast.error(
            'Employee added, onboarding incomplete',
            `${name} was created, but ${incomplete.length === 1 ? 'one onboarding step' : `${incomplete.length} onboarding steps`} failed (${incomplete.join(', ')}). See the History tab and ask an admin to retry.`,
          );
        } else {
          toast.success('Employee added', `${name} was created.`);
        }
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
      <fieldset className="flex flex-col gap-2" data-testid="work-email">
        <legend className="mb-1 text-[13px] font-bold">Work email</legend>
        <div role="radiogroup" aria-label="Work email" className="grid gap-2 sm:grid-cols-2">
          {(
            [
              ['have', 'I have their work email', 'Already set up in Google Workspace'],
              ['create', 'Create it in Google Workspace', 'The system makes the mailbox'],
            ] as const
          ).map(([m, title, sub]) => (
            <button
              key={m}
              type="button"
              role="radio"
              aria-checked={mailMode === m}
              data-testid={`email-mode-${m}`}
              onClick={() => {
                setMailMode(m);
                setV((s) => ({ ...s, email: '' }));
                setErrors((e) => ({ ...e, email: '' }));
                suggest.reset();
              }}
              className={`rounded-ctl border px-3.5 py-2.5 text-left ${mailMode === m ? 'border-royal bg-tint' : 'border-[#D5E2F5] bg-white'}`}
            >
              <span className="block text-sm font-bold">{title}</span>
              <span className="block text-xs text-muted">{sub}</span>
            </button>
          ))}
        </div>
        {mailMode === 'have' ? (
          <TextField name="email" label="Email address" type="email" required value={v.email} onChange={set('email')} error={errors.email} autoComplete="off" hint="If this mailbox does not exist yet, it is created for them." />
        ) : (
          <div className="flex flex-col gap-2" data-testid="email-create">
            <div className="flex flex-wrap items-center gap-3">
              <button
                type="button"
                data-testid="btn-suggest-email"
                disabled={!v.first_name.trim() || !v.last_name.trim() || suggest.isPending}
                onClick={() => {
                  setV((s) => ({ ...s, email: '' }));
                  suggest.mutate({ first_name: v.first_name.trim(), last_name: v.last_name.trim() });
                }}
                className="inline-flex h-10 items-center rounded-ctl border border-[#D5E2F5] bg-white px-4 text-sm font-bold disabled:opacity-50"
              >
                {suggest.isPending ? 'Checking Google Workspace…' : 'Suggest an address'}
              </button>
              <span className="text-[13px] text-muted">
                {!v.first_name.trim() || !v.last_name.trim() ? 'Enter the first and last name first.' : 'Checked against HR and Google Workspace.'}
              </span>
            </div>
            {suggest.isError ? (
              <p role="alert" data-testid="email-suggest-error" className="text-[13px] font-semibold text-bad">
                {errorMessage(suggest.error)}
              </p>
            ) : null}
            {suggest.data && !suggest.data.connected ? (
              <p role="alert" data-testid="email-not-connected" className="text-[13px] font-semibold text-bad">
                Google Workspace is not connected. Connect it under Integrations, or choose &quot;I have their work email&quot;.
              </p>
            ) : null}
            {suggest.data && suggest.data.connected && !suggest.data.domain ? (
              <p role="alert" className="text-[13px] font-semibold text-bad">
                Set the primary domain on the Google Workspace connection first.
              </p>
            ) : null}
            {suggest.data && suggest.data.options.length > 0 ? (
              <ul role="radiogroup" aria-label="Suggested addresses" className="flex flex-col gap-1.5" data-testid="email-options">
                {suggest.data.options.map((o) => (
                  <li key={o.email}>
                    <button
                      type="button"
                      role="radio"
                      aria-checked={v.email === o.email}
                      disabled={!o.available}
                      data-testid="email-option"
                      onClick={() => set('email')(o.email)}
                      className={`flex w-full items-center justify-between gap-3 rounded-ctl border px-3 py-2 text-left text-sm ${v.email === o.email ? 'border-royal bg-tint' : 'border-[#D5E2F5] bg-white'} disabled:opacity-60`}
                    >
                      <span className="font-bold">{o.email}</span>
                      <span className="text-xs text-muted">
                        {o.available ? 'Free' : o.reason === 'in_google' ? 'Taken in Google Workspace' : 'Used in HR'}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            ) : null}
            <p className="text-[13px] text-muted" data-testid="email-create-note">
              {v.email
                ? `The mailbox ${v.email} is created in Google Workspace when you add them.`
                : 'If you pick nothing, the first free address is used.'}
            </p>
            {errors.email ? <p role="alert" className="text-[13px] font-semibold text-bad">{errors.email}</p> : null}
          </div>
        )}
      </fieldset>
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
      <div className="flex flex-col gap-3" data-testid="onboarding-bio">
        <p className="text-[13px] font-bold">Personal details <span className="font-medium text-muted">(optional, can be added later)</span></p>
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField name="gender" label="Gender" value={v.gender} onChange={set('gender')} options={GENDERS} placeholder="Not set" />
          <SelectField name="marital_status" label="Marital status" value={v.marital_status} onChange={set('marital_status')} options={MARITAL} placeholder="Not set" />
        </div>
        <TextField name="date_of_birth" label="Date of birth" type="date" value={v.date_of_birth} onChange={set('date_of_birth')} error={errors.date_of_birth} />
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField name="blood_group" label="Blood group" value={v.blood_group} onChange={set('blood_group')} options={BLOOD_GROUPS} placeholder="Not set" />
          <SelectField name="genotype" label="Genotype" value={v.genotype} onChange={set('genotype')} options={GENOTYPES} placeholder="Not set" />
        </div>
      </div>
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
