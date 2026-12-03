'use client';

import { useEffect, useState } from 'react';
import { useToast } from '@/components/ui';
import { useEntities } from '@/features/dashboard/hooks';
import { usePersonAction, useRefData, useReveal } from '@/features/people/hooks';
import { EXIT_REASONS, type PersonDetail } from '@/features/people/schemas';
import { errorMessage, isApiError } from '@/lib/errors';
import { FormDialog, SelectField, TextAreaField, TextField } from './form';

type Errors = Record<string, string>;

function useActionForm<T extends Record<string, string>>(
  open: boolean,
  initial: T,
  action: 'transfer' | 'promote' | 'terminate',
  personId: string,
  onDone: (resp: unknown) => void,
  successTitle: string,
  validate: (v: T) => Errors,
  toBody: (v: T) => Record<string, unknown>,
) {
  const toast = useToast();
  const [v, setV] = useState<T>(initial);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const mut = usePersonAction(personId, action);
  useEffect(() => {
    if (open) {
      setV(initial);
      setErrors({});
      setFormError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const set = (k: keyof T) => (val: string) => setV((s) => ({ ...s, [k]: val }));
  const submit = () => {
    const e = validate(v);
    setErrors(e);
    setFormError(null);
    if (Object.keys(e).length) return;
    mut.mutate(toBody(v), {
      onSuccess: (resp) => {
        toast.success(successTitle);
        onDone(resp);
      },
      onError: (err) => {
        if (isApiError(err) && err.isValidation && Object.keys(err.fieldErrors).length) setErrors(err.fieldErrors);
        else setFormError(errorMessage(err));
      },
    });
  };
  return { v, set, errors, formError, submit, pending: mut.isPending };
}

const today = () => new Date().toISOString().slice(0, 10);
const req = (v: Record<string, string>, ...keys: string[]): Errors =>
  Object.fromEntries(keys.filter((k) => !v[k]?.trim()).map((k) => [k, 'This field is required']));

export function PromoteDialog({ person, open, onClose }: { person: PersonDetail; open: boolean; onClose: () => void }) {
  const grades = useRefData('grades');
  const f = useActionForm(
    open,
    { job_title: person.job_title ?? '', grade: person.grade ?? '', effective: today(), reason: '' },
    'promote',
    person.id,
    onClose,
    'Promotion recorded',
    (v) => req(v, 'job_title', 'effective'),
    (v) => ({ job_title: v.job_title.trim(), grade: v.grade || undefined, effective: v.effective, reason: v.reason || undefined }),
  );
  return (
    <FormDialog name="promote" open={open} onClose={onClose} title="Promote" description="Effective-dated; shows in the employee history." submitLabel="Promote" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="job_title" label="New job title" required value={f.v.job_title} onChange={f.set('job_title')} error={f.errors.job_title} />
      <SelectField name="grade" label="Grade" value={f.v.grade} onChange={f.set('grade')} placeholder="Keep current grade" options={(grades.data ?? []).map((g) => ({ value: g.id, label: g.name }))} error={f.errors.grade} />
      <TextField name="effective" label="Effective date" type="date" required value={f.v.effective} onChange={f.set('effective')} error={f.errors.effective} />
      <TextAreaField name="reason" label="Note" value={f.v.reason} onChange={f.set('reason')} error={f.errors.reason} />
    </FormDialog>
  );
}

export function TransferDialog({ person, open, onClose }: { person: PersonDetail; open: boolean; onClose: () => void }) {
  const entities = useEntities();
  const locations = useRefData('locations');
  const f = useActionForm(
    open,
    { entity: person.entity_id ?? '', department: person.department ?? '', location: '', effective: today(), reason: '' },
    'transfer',
    person.id,
    onClose,
    'Transfer recorded',
    (v) => req(v, 'effective'),
    (v) => ({ entity_id: v.entity || undefined, department: v.department.trim() || undefined, location_id: v.location || undefined, effective: v.effective, reason: v.reason || undefined }),
  );
  return (
    <FormDialog name="transfer" open={open} onClose={onClose} title="Transfer" description="Move to another entity, department or location." submitLabel="Transfer" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <SelectField name="entity" label="Entity" value={f.v.entity} onChange={f.set('entity')} options={(entities.data ?? []).map((e) => ({ value: e.id, label: e.name }))} placeholder="Keep current entity" error={f.errors.entity_id ?? f.errors.entity} />
      <TextField name="department" label="Department" value={f.v.department} onChange={f.set('department')} error={f.errors.department} />
      <SelectField name="location" label="Location" value={f.v.location} onChange={f.set('location')} options={(locations.data ?? []).map((l) => ({ value: l.id, label: l.name }))} placeholder="Keep current location" error={f.errors.location_id ?? f.errors.location} />
      <TextField name="effective" label="Effective date" type="date" required value={f.v.effective} onChange={f.set('effective')} error={f.errors.effective} />
      <TextAreaField name="reason" label="Note" value={f.v.reason} onChange={f.set('reason')} error={f.errors.reason} />
    </FormDialog>
  );
}

export function TerminateDialog({
  person,
  open,
  onClose,
  onDone,
}: {
  person: PersonDetail;
  open: boolean;
  onClose: () => void;
  onDone: (resp: unknown) => void;
}) {
  const f = useActionForm(
    open,
    { last_day: '', reason: 'resignation', notes: '' },
    'terminate',
    person.id,
    (r) => {
      onDone(r);
      onClose();
    },
    'Termination recorded',
    (v) => req(v, 'last_day', 'reason'),
    (v) => ({ last_day: v.last_day, reason: v.reason, notes: v.notes || undefined }),
  );
  return (
    <FormDialog name="terminate" open={open} onClose={onClose} title="Terminate employment" description="Starts offboarding. Access is removed on the last day at 17:00." submitLabel="Terminate" submitVariant="danger" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="last_day" label="Last working day" type="date" required value={f.v.last_day} onChange={f.set('last_day')} error={f.errors.last_day} />
      <SelectField name="reason" label="Reason" required value={f.v.reason} onChange={f.set('reason')} options={EXIT_REASONS} error={f.errors.reason} />
      <TextAreaField name="notes" label="Notes" value={f.v.notes} onChange={f.set('notes')} error={f.errors.notes} hint="Visible to HR only." />
    </FormDialog>
  );
}

/** Step-up reveal: asks for the authenticator code, the API audits the view. */
export function RevealDialog({
  personId,
  field,
  label,
  onClose,
  onRevealed,
}: {
  personId: string;
  field: string | null;
  label: string;
  onClose: () => void;
  onRevealed: (field: string, value: string) => void;
}) {
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const reveal = useReveal(personId);
  useEffect(() => {
    setCode('');
    setError(null);
  }, [field]);
  return (
    <FormDialog
      name="reveal"
      open={field !== null}
      onClose={onClose}
      title={`View ${label}`}
      description="Enter your authenticator code. This view is recorded in the audit log."
      submitLabel="Reveal"
      loading={reveal.isPending}
      formError={error}
      onSubmit={() => {
        if (!/^\d{6}$/.test(code.trim())) return setError('Enter the 6 digit code from your authenticator app.');
        setError(null);
        reveal.mutate(
          { field: field ?? '', mfa_code: code.trim() },
          {
            onSuccess: (r) => {
              onRevealed(r.field || (field ?? ''), r.value);
              onClose();
            },
            onError: (e) => setError(errorMessage(e)),
          },
        );
      }}
    >
      <TextField name="mfa_code" label="Authenticator code" value={code} onChange={setCode} autoComplete="one-time-code" error={null} placeholder="123456" />
    </FormDialog>
  );
}

