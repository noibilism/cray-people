'use client';

import { useAddDependant, useSaveProfile } from '@/features/people/hooks';
import { BLOOD_GROUPS, GENDERS, GENOTYPES } from './bioOptions';
import { diff, useDialogForm, type DialogProps, type Errors } from './PersonTabDialogs';
import { FormDialog, SelectField, TextAreaField, TextField } from './form';

const PHONE = /^\+?[0-9][0-9 ()-]{5,30}$/;
const trim = (s: string) => s.trim();

export function HealthDialog({ person, open, onClose }: DialogProps) {
  const o = person.overview ?? {};
  const save = useSaveProfile(person.id);
  const initial = { blood_group: o.blood_group ?? '', genotype: o.genotype ?? '' };
  const f = useDialogForm({
    open,
    initial,
    validate: () => ({}),
    run: async (v) => {
      const body = diff(v, initial);
      if (Object.keys(body).length === 0) throw new Error('Change at least one detail before saving.');
      await save.mutateAsync(body);
    },
    success: 'Health information saved',
    onDone: onClose,
  });
  return (
    <FormDialog name="health" open={open} onClose={onClose} title="Edit health information" description="Used for emergencies and medical cover. Only HR can see this, and changes are logged." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField name="blood_group" label="Blood group" value={f.v.blood_group} onChange={f.set('blood_group')} error={f.errors.blood_group} options={BLOOD_GROUPS} placeholder="Not set" />
        <SelectField name="genotype" label="Genotype" value={f.v.genotype} onChange={f.set('genotype')} error={f.errors.genotype} options={GENOTYPES} placeholder="Not set" />
      </div>
    </FormDialog>
  );
}

export function NextOfKinDialog({ person, open, onClose }: DialogProps) {
  const o = person.overview ?? {};
  const save = useSaveProfile(person.id);
  const initial = {
    next_of_kin_name: o.next_of_kin_name ?? '',
    next_of_kin_relationship: o.next_of_kin_relationship ?? '',
    next_of_kin_phone: o.next_of_kin_phone ?? '',
    next_of_kin_address: o.next_of_kin_address ?? '',
  };
  const had = Boolean(initial.next_of_kin_name);
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.next_of_kin_name)) e.next_of_kin_name = 'Name is required';
      if (trim(v.next_of_kin_phone) && !PHONE.test(trim(v.next_of_kin_phone))) e.next_of_kin_phone = 'Enter a valid phone number';
      return e;
    },
    run: (v) => save.mutateAsync(diff(v, initial)),
    success: had ? 'Next of kin saved' : 'Next of kin added',
    onDone: onClose,
  });
  return (
    <FormDialog name="next-of-kin" open={open} onClose={onClose} title={had ? 'Edit next of kin' : 'Add next of kin'} description="Who we contact about this person's affairs. This can be different from the emergency contact." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="next_of_kin_name" label="Name" required value={f.v.next_of_kin_name} onChange={f.set('next_of_kin_name')} error={f.errors.next_of_kin_name} autoComplete="off" />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="next_of_kin_relationship" label="Relationship" value={f.v.next_of_kin_relationship} onChange={f.set('next_of_kin_relationship')} error={f.errors.next_of_kin_relationship} placeholder="Spouse, parent, sibling" autoComplete="off" />
        <TextField name="next_of_kin_phone" label="Phone" type="tel" value={f.v.next_of_kin_phone} onChange={f.set('next_of_kin_phone')} error={f.errors.next_of_kin_phone} autoComplete="off" />
      </div>
      <TextAreaField name="next_of_kin_address" label="Address" value={f.v.next_of_kin_address} onChange={f.set('next_of_kin_address')} error={f.errors.next_of_kin_address} />
    </FormDialog>
  );
}

const RELATIONS = [
  { value: 'spouse', label: 'Spouse' },
  { value: 'child', label: 'Child' },
  { value: 'parent', label: 'Parent' },
  { value: 'sibling', label: 'Sibling' },
  { value: 'other', label: 'Other' },
];

export function DependantDialog({ person, open, onClose }: DialogProps) {
  const add = useAddDependant(person.id);
  const initial = { full_name: '', relationship: 'child', date_of_birth: '', gender: '' };
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.full_name)) e.full_name = 'Name is required';
      if (trim(v.date_of_birth) && trim(v.date_of_birth) > new Date().toISOString().slice(0, 10)) e.date_of_birth = 'Date of birth cannot be in the future';
      return e;
    },
    run: (v) => {
      const body: Record<string, unknown> = { full_name: trim(v.full_name), relationship: v.relationship };
      if (trim(v.date_of_birth)) body.date_of_birth = trim(v.date_of_birth);
      if (v.gender) body.gender = v.gender;
      return add.mutateAsync(body);
    },
    success: 'Dependant added',
    onDone: onClose,
  });
  return (
    <FormDialog name="dependant" open={open} onClose={onClose} title="Add dependant" description="Family members for medical cover and benefits." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="full_name" label="Full name" required value={f.v.full_name} onChange={f.set('full_name')} error={f.errors.full_name} autoComplete="off" />
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField name="relationship" label="Relationship" required value={f.v.relationship} onChange={f.set('relationship')} error={f.errors.relationship} options={RELATIONS} />
        <SelectField name="gender" label="Gender" value={f.v.gender} onChange={f.set('gender')} error={f.errors.gender} options={GENDERS} placeholder="Not set" />
      </div>
      <TextField name="date_of_birth" label="Date of birth" type="date" value={f.v.date_of_birth} onChange={f.set('date_of_birth')} error={f.errors.date_of_birth} />
    </FormDialog>
  );
}
