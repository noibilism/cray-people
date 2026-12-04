'use client';

import { useState, type FormEvent } from 'react';
import { GENDERS, MARITAL } from '@/components/admin/people/bioOptions';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { Field, Input, Select, Textarea } from '@/components/ui/Form';
import { Modal } from '@/components/ui/Modal';
import { useToast } from '@/components/ui/Toast';
import { ApiError, errorMessage } from '@/lib/errors';
import { useChangeRequests, useRequestBioChanges } from '@/features/profile/hooks';
import { BIO_COUNTRY, BIO_PHONE, FIELD_LABELS, type BioField, type Profile } from '@/features/profile/schemas';

const optionLabel = (opts: { value: string; label: string }[], v: string | null) =>
  opts.find((o) => o.value === v)?.label ?? v ?? '';

type Row = { field: BioField; label: string; show: (p: Profile) => string };
const text = (field: BioField): Row => ({ field, label: FIELD_LABELS[field] ?? field, show: (p) => p[field] ?? '' });

const PERSONAL: Row[] = [
  { field: 'gender', label: 'Gender', show: (p) => optionLabel(GENDERS, p.gender) },
  { field: 'marital_status', label: 'Marital status', show: (p) => optionLabel(MARITAL, p.marital_status) },
  text('nationality'),
  text('state_of_origin'),
  text('lga'),
  text('alternate_phone'),
  text('city'),
  text('state'),
  text('country_of_residence'),
];
const KIN: Row[] = [
  text('next_of_kin_name'),
  text('next_of_kin_relationship'),
  text('next_of_kin_phone'),
  text('next_of_kin_address'),
];

function Dl({ rows, p, pending }: { rows: Row[]; p: Profile; pending: Set<string> }) {
  return (
    <dl className="grid grid-cols-1 gap-x-6 sm:grid-cols-2">
      {rows.map((r) => (
        <div key={r.field} className="min-w-0 py-2.5">
          <dt className="text-xs font-semibold text-muted">{r.label}</dt>
          <dd data-testid={`bio-${r.field}`} className="mt-0.5 break-words text-sm font-semibold">
            {r.show(p) || <span className="text-muted">Not provided</span>}
            {pending.has(r.field) ? (
              <span className="ml-2 text-xs font-semibold text-warn">Change waiting for HR</span>
            ) : null}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Bio data (personal details and next of kin). Blood group and genotype are HR only and not shown. */
export function BioPanels({ profile }: { profile: Profile }) {
  const [open, setOpen] = useState(false);
  const cr = useChangeRequests();
  const pending = new Set((cr.data ?? []).filter((c) => c.status === 'pending').map((c) => c.field));
  return (
    <>
      <Panel
        title="Personal details"
        description="Changes are checked by HR before they show here."
        actions={
          <Button size="sm" variant="outline" data-testid="btn-request-bio" onClick={() => setOpen(true)}>
            Request a change
          </Button>
        }
      >
        <div data-testid="bio-personal">
          <Dl rows={PERSONAL} p={profile} pending={pending} />
        </div>
      </Panel>
      <Panel title="Next of kin" description="The person we contact about your affairs.">
        <div data-testid="bio-kin">
          <Dl rows={KIN} p={profile} pending={pending} />
        </div>
      </Panel>
      <BioChangeDialog open={open} onClose={() => setOpen(false)} profile={profile} />
    </>
  );
}

const initialOf = (p: Profile): Record<BioField, string> => ({
  gender: p.gender ?? '',
  marital_status: p.marital_status ?? '',
  nationality: p.nationality ?? '',
  state_of_origin: p.state_of_origin ?? '',
  lga: p.lga ?? '',
  alternate_phone: p.alternate_phone ?? '',
  city: p.city ?? '',
  state: p.state ?? '',
  country_of_residence: p.country_of_residence ?? '',
  next_of_kin_name: p.next_of_kin_name ?? '',
  next_of_kin_relationship: p.next_of_kin_relationship ?? '',
  next_of_kin_phone: p.next_of_kin_phone ?? '',
  next_of_kin_address: p.next_of_kin_address ?? '',
});

function BioForm({ profile, onClose }: { profile: Profile; onClose: () => void }) {
  const toast = useToast();
  const req = useRequestBioChanges();
  const initial = initialOf(profile);
  const [v, setV] = useState(initial);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const set = (k: BioField) => (e: { target: { value: string } }) => setV((s) => ({ ...s, [k]: e.target.value }));

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    const errs: Record<string, string> = {};
    const changes: Record<string, string> = {};
    for (const k of Object.keys(v) as BioField[]) {
      const val = v[k].trim();
      if (val === initial[k]) continue;
      if (val === '') errs[k] = 'Enter a value, or leave it as it was';
      else if ((k === 'alternate_phone' || k === 'next_of_kin_phone') && !BIO_PHONE.test(val))
        errs[k] = 'Enter a valid phone number';
      else if ((k === 'nationality' || k === 'country_of_residence') && !BIO_COUNTRY.test(val))
        errs[k] = 'Use a two letter country code, for example NG';
      else changes[k] = val;
    }
    setErrors(errs);
    if (Object.keys(errs).length) return;
    if (Object.keys(changes).length === 0) return setFormError('Change at least one detail');
    try {
      const n = await req.mutateAsync(changes);
      toast.success('Sent to HR for checking', `${n} ${n === 1 ? 'change' : 'changes'} waiting for approval.`);
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.isValidation && Object.keys(err.fieldErrors).length) {
        // the API names the field "value" for a single request; show it on the first changed field
        const fe = err.fieldErrors;
        setErrors(fe.value ? { [Object.keys(changes)[0] ?? 'form']: fe.value } : fe);
      } else setFormError(errorMessage(err));
    }
  };

  const input = (k: BioField, label: string, hint?: string) => (
    <Field label={label} error={errors[k]} hint={hint}>
      <Input data-testid={`field-${k}`} value={v[k]} onChange={set(k)} autoComplete="off" />
    </Field>
  );
  const select = (k: BioField, label: string, opts: { value: string; label: string }[]) => (
    <Field label={label} error={errors[k]}>
      <Select data-testid={`field-${k}`} value={v[k]} onChange={set(k)}>
        <option value="">Not set</option>
        {opts.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </Select>
    </Field>
  );

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-[13px] text-muted">
        Each change you make is sent to HR. Your profile keeps the current value until HR approves it.
      </p>
      {formError ? (
        <div
          role="alert"
          data-testid="form-error"
          className="rounded-ctl border border-[#F5C2C2] bg-bad-bg px-3.5 py-2.5 text-sm font-semibold text-bad"
        >
          {formError}
        </div>
      ) : null}
      <div className="grid gap-4 sm:grid-cols-2">
        {select('gender', 'Gender', GENDERS)}
        {select('marital_status', 'Marital status', MARITAL)}
        {input('nationality', 'Nationality', 'Two letter country code, for example NG.')}
        {input('country_of_residence', 'Country of residence', 'Two letter country code.')}
        {input('state_of_origin', 'State of origin')}
        {input('lga', 'Local government area')}
        {input('city', 'City')}
        {input('state', 'State')}
        {input('alternate_phone', 'Alternate phone')}
      </div>
      <h3 className="pt-1 text-sm font-extrabold">Next of kin</h3>
      <div className="grid gap-4 sm:grid-cols-2">
        {input('next_of_kin_name', 'Name')}
        {input('next_of_kin_relationship', 'Relationship')}
        {input('next_of_kin_phone', 'Phone')}
      </div>
      <Field label="Address" error={errors.next_of_kin_address}>
        <Textarea
          data-testid="field-next_of_kin_address"
          value={v.next_of_kin_address}
          onChange={set('next_of_kin_address')}
        />
      </Field>
      <div className="flex flex-wrap justify-end gap-2.5">
        <Button type="button" variant="outline" data-testid="btn-cancel" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" data-testid="btn-submit" loading={req.isPending}>
          Send for review
        </Button>
      </div>
    </form>
  );
}

function BioChangeDialog({ open, onClose, profile }: { open: boolean; onClose: () => void; profile: Profile }) {
  return (
    <Modal open={open} onClose={onClose} title="Request a change to my personal details">
      <div data-testid="dialog-bio-change">
        <BioForm profile={profile} onClose={onClose} />
      </div>
    </Modal>
  );
}
