'use client';

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { SearchableSelect, useToast, type SearchableOption } from '@/components/ui';
import {
  useAddHistoryNote,
  useAdjustLeave,
  useAssignAsset,
  useAssignCourse,
  useCourseOptions,
  useDocumentAction,
  useInStockAssets,
  useLeaveTypes,
  useManagerOptions,
  useRefData,
  useSaveBank,
  useSaveProfile,
  useSetLoginRoles,
  useUpdatePerson,
  useUploadPersonDocument,
} from '@/features/people/hooks';
import type { PersonDetail } from '@/features/people/schemas';
import { useRoles } from '@/features/settings/hooks';
import { ApiError, errorMessage, isApiError } from '@/lib/errors';
import { FormDialog, FormField, PickField, SelectField, TextAreaField, TextField } from './form';

export type Errors = Record<string, string>;

export const DOC_KINDS = [
  { value: 'government_id', label: 'Government ID' },
  { value: 'contract', label: 'Employment contract' },
  { value: 'certificate', label: 'Certificate' },
  { value: 'tax', label: 'Tax document' },
  { value: 'bank_letter', label: 'Bank letter' },
  { value: 'visa', label: 'Visa or work permit' },
  { value: 'medical', label: 'Medical' },
  { value: 'other', label: 'Other' },
];
export const EMPLOYMENT_TYPES = [
  { value: 'full_time', label: 'Full time' },
  { value: 'part_time', label: 'Part time' },
  { value: 'contract', label: 'Contract' },
  { value: 'intern', label: 'Intern' },
];
const DOC_EXT = /\.(pdf|png|jpe?g|docx?)$/i;
const DOC_MAX_BYTES = 10 * 1024 * 1024;
const PHONE = /^\+?[0-9][0-9 ()-]{5,30}$/;
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const ISO_DATE = /^\d{4}-\d{2}-\d{2}$/;
const todayIso = () => new Date().toISOString().slice(0, 10);

export { BLOOD_GROUPS, GENDERS, GENOTYPES, MARITAL } from './bioOptions';
import { GENDERS, MARITAL } from './bioOptions';

const trim = (s: string) => s.trim();
export const ACCOUNT_NAME_MISMATCH = "Account name must match the employee's name";

/**
 * Shared state for the record dialogs: reset when the dialog opens, validate client side, map the API's field
 * reasons onto the fields (anything that has no field is shown at the top), toast on success, close.
 */
export function useDialogForm<T extends Record<string, string>>(o: {
  open: boolean;
  initial: T;
  validate: (v: T) => Errors;
  run: (v: T) => Promise<unknown>;
  success: string;
  successDetail?: string;
  onDone: () => void;
  /** server field name -> form field name */
  fieldMap?: Record<string, string>;
}) {
  const toast = useToast();
  const [v, setV] = useState<T>(o.initial);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  useEffect(() => {
    if (o.open) {
      setV(o.initial);
      setErrors({});
      setFormError(null);
      setPending(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [o.open]);
  const set = (k: keyof T) => (val: string) => setV((s) => ({ ...s, [k]: val }));
  const submit = async () => {
    const e = o.validate(v);
    setErrors(e);
    setFormError(null);
    if (Object.keys(e).length) return;
    setPending(true);
    try {
      await o.run(v);
      toast.success(o.success, o.successDetail);
      o.onDone();
    } catch (err) {
      if (isApiError(err) && err.isValidation && Object.keys(err.fieldErrors).length) {
        const mapped: Errors = {};
        const rest: string[] = [];
        for (const [k, msg] of Object.entries(err.fieldErrors)) {
          const f = o.fieldMap?.[k] ?? k;
          if (f in v) mapped[f] = msg;
          else rest.push(`${k.replace(/_/g, ' ')} ${msg}`);
        }
        setErrors(mapped);
        if (rest.length) setFormError(rest.join('. '));
      } else {
        setFormError(errorMessage(err));
      }
    } finally {
      setPending(false);
    }
  };
  return { v, set, errors, formError, submit, pending };
}

/** Only the keys whose value changed; '' becomes null so the API clears the field. */
export function diff<T extends Record<string, string>>(now: T, was: T, keys: (keyof T)[] = Object.keys(now) as (keyof T)[]) {
  const out: Record<string, unknown> = {};
  for (const k of keys) {
    const a = String(now[k] ?? '').trim();
    if (a !== String(was[k] ?? '').trim()) out[k as string] = a === '' ? null : a;
  }
  return out;
}

function SearchPick({
  name,
  label,
  value,
  onChange,
  options,
  loading,
  error,
  hint,
  placeholder,
  emptyLabel,
  noResultsLabel,
  required,
  disabled,
}: {
  name: string;
  label: ReactNode;
  value: string;
  onChange: (v: string) => void;
  options: readonly SearchableOption[];
  loading?: boolean;
  error?: string | null | undefined;
  hint?: ReactNode;
  placeholder?: string;
  emptyLabel?: string;
  noResultsLabel?: string;
  required?: boolean;
  disabled?: boolean;
}) {
  return (
    <FormField name={name} label={label} error={error} hint={hint} required={required}>
      {(p) => (
        <SearchableSelect
          id={p.id}
          name={p.name}
          data-testid={p['data-testid']}
          aria-invalid={p['aria-invalid']}
          aria-describedby={p['aria-describedby']}
          options={options}
          value={value}
          onChange={onChange}
          loading={loading ?? false}
          placeholder={placeholder}
          emptyLabel={emptyLabel}
          noResultsLabel={noResultsLabel}
          required={required}
          disabled={disabled}
          clearable={!required && !emptyLabel}
        />
      )}
    </FormField>
  );
}

export interface DialogProps {
  person: PersonDetail;
  open: boolean;
  onClose: () => void;
}

// ---------- Overview ----------

export function EditPersonalDialog({ person, open, onClose }: DialogProps) {
  const o = person.overview ?? {};
  const profile = useSaveProfile(person.id);
  const names = useUpdatePerson(person.id);
  const initial = {
    first_name: person.first_name ?? '',
    last_name: person.last_name ?? '',
    preferred_name: (person as { preferred_name?: string | null }).preferred_name ?? '',
    legal_name: o.legal_name ?? '',
    date_of_birth: '',
    national_id: '',
    gender: o.gender ?? '',
    marital_status: o.marital_status ?? '',
    nationality: o.nationality ?? '',
    state_of_origin: o.state_of_origin ?? '',
    lga: o.lga ?? '',
  };
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.first_name)) e.first_name = 'First name is required';
      if (!trim(v.last_name)) e.last_name = 'Last name is required';
      if (trim(v.date_of_birth)) {
        const d = trim(v.date_of_birth);
        if (!ISO_DATE.test(d) || Number.isNaN(Date.parse(d))) e.date_of_birth = 'Enter a valid date';
        else if (d > new Date(Date.now() - 14 * 365.25 * 864e5).toISOString().slice(0, 10) || d < '1900-01-01') e.date_of_birth = 'Enter a plausible date of birth';
      }
      if (trim(v.national_id) && (trim(v.national_id).length < 4 || trim(v.national_id).length > 40)) e.national_id = 'Use 4 to 40 characters';
      return e;
    },
    run: async (v) => {
      const nameBody = diff(v, initial, ['first_name', 'last_name', 'preferred_name']);
      const profBody = diff(v, initial, ['legal_name', 'gender', 'marital_status', 'nationality', 'state_of_origin', 'lga']);
      if (trim(v.date_of_birth)) profBody.date_of_birth = trim(v.date_of_birth);
      if (trim(v.national_id)) profBody.national_id = trim(v.national_id);
      if (Object.keys(nameBody).length === 0 && Object.keys(profBody).length === 0) throw new Error('Change at least one detail before saving.');
      if (Object.keys(nameBody).length) await names.mutateAsync(nameBody);
      if (Object.keys(profBody).length) await profile.mutateAsync(profBody);
    },
    success: 'Personal details saved',
    onDone: onClose,
  });
  return (
    <FormDialog name="personal" open={open} onClose={onClose} title="Edit personal details" description="Changes are recorded in the audit log." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="first_name" label="First name" required value={f.v.first_name} onChange={f.set('first_name')} error={f.errors.first_name} autoComplete="off" />
        <TextField name="last_name" label="Last name" required value={f.v.last_name} onChange={f.set('last_name')} error={f.errors.last_name} autoComplete="off" />
      </div>
      <TextField name="preferred_name" label="Preferred name" value={f.v.preferred_name} onChange={f.set('preferred_name')} error={f.errors.preferred_name} autoComplete="off" />
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField name="gender" label="Gender" value={f.v.gender} onChange={f.set('gender')} error={f.errors.gender} options={GENDERS} placeholder="Not set" />
        <SelectField name="marital_status" label="Marital status" value={f.v.marital_status} onChange={f.set('marital_status')} error={f.errors.marital_status} options={MARITAL} placeholder="Not set" />
      </div>
      <PickField kind="country" name="nationality" label="Nationality" value={f.v.nationality} onChange={f.set('nationality')} error={f.errors.nationality} />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="state_of_origin" label="State of origin" value={f.v.state_of_origin} onChange={f.set('state_of_origin')} error={f.errors.state_of_origin} autoComplete="off" />
        <TextField name="lga" label="Local government area" value={f.v.lga} onChange={f.set('lga')} error={f.errors.lga} autoComplete="off" />
      </div>
      <TextField name="legal_name" label="Legal name" value={f.v.legal_name} onChange={f.set('legal_name')} error={f.errors.legal_name} hint="As on their government ID." autoComplete="off" />
      <TextField
        name="date_of_birth"
        label="Date of birth"
        type="date"
        value={f.v.date_of_birth}
        onChange={f.set('date_of_birth')}
        error={f.errors.date_of_birth}
        hint={o.date_of_birth_masked ? 'A date is on file and hidden. Leave empty to keep it.' : 'Stored encrypted.'}
      />
      <TextField
        name="national_id"
        label="National ID number"
        value={f.v.national_id}
        onChange={f.set('national_id')}
        error={f.errors.national_id}
        hint={o.national_id_masked ? `On file (${o.national_id_masked}). Leave empty to keep it.` : 'Stored encrypted.'}
        autoComplete="off"
      />
    </FormDialog>
  );
}

export function EditContactDialog({ person, open, onClose }: DialogProps) {
  const o = person.overview ?? {};
  const update = useUpdatePerson(person.id);
  const initial = { phone: o.phone ?? '', personal_email: o.personal_email ?? '', alternate_phone: o.alternate_phone ?? '' };
  const save = useSaveProfile(person.id);
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (trim(v.phone) && !PHONE.test(trim(v.phone))) e.phone = 'Enter a valid phone number, for example +234 801 234 5678';
      if (trim(v.alternate_phone) && !PHONE.test(trim(v.alternate_phone))) e.alternate_phone = 'Enter a valid phone number';
      if (trim(v.personal_email) && !EMAIL.test(trim(v.personal_email))) e.personal_email = 'Enter a valid email address';
      return e;
    },
    run: async (v) => {
      const body = diff(v, initial, ['phone', 'personal_email']);
      const prof = diff(v, initial, ['alternate_phone']);
      if (Object.keys(body).length === 0 && Object.keys(prof).length === 0) throw new Error('Change at least one detail before saving.');
      if (Object.keys(body).length) await update.mutateAsync(body);
      if (Object.keys(prof).length) await save.mutateAsync(prof);
    },
    success: 'Contact details saved',
    onDone: onClose,
  });
  return (
    <FormDialog name="contact" open={open} onClose={onClose} title="Edit contact details" description={`Work email (${o.work_email ?? person.email ?? 'not set'}) is changed by IT.`} loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="phone" label="Phone" type="tel" value={f.v.phone} onChange={f.set('phone')} error={f.errors.phone} autoComplete="off" placeholder="+234 801 234 5678" />
      <TextField name="alternate_phone" label="Alternate phone" type="tel" value={f.v.alternate_phone} onChange={f.set('alternate_phone')} error={f.errors.alternate_phone} autoComplete="off" />
      <TextField name="personal_email" label="Personal email" type="email" value={f.v.personal_email} onChange={f.set('personal_email')} error={f.errors.personal_email} autoComplete="off" />
    </FormDialog>
  );
}

export function EditAddressDialog({ person, open, onClose }: DialogProps) {
  const save = useSaveProfile(person.id);
  const initial = {
    address: person.overview?.home_address ?? '',
    city: person.overview?.city ?? '',
    state: person.overview?.state ?? '',
    country_of_residence: person.overview?.country_of_residence ?? '',
  };
  const had = Boolean(initial.address);
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.address)) e.address = 'Enter the home address';
      else if (trim(v.address).length > 300) e.address = 'Use 300 characters or fewer';
      return e;
    },
    run: (v) => save.mutateAsync({ address: trim(v.address), ...diff(v, initial, ['city', 'state', 'country_of_residence']) }),
    success: had ? 'Address saved' : 'Address added',
    onDone: onClose,
  });
  return (
    <FormDialog name="address" open={open} onClose={onClose} title={had ? 'Edit home address' : 'Add home address'} loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextAreaField name="address" label="Home address" required value={f.v.address} onChange={f.set('address')} error={f.errors.address} />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="city" label="City" value={f.v.city} onChange={f.set('city')} error={f.errors.city} autoComplete="off" />
        <TextField name="state" label="State" value={f.v.state} onChange={f.set('state')} error={f.errors.state} autoComplete="off" />
      </div>
      <PickField kind="country" name="country_of_residence" label="Country of residence" value={f.v.country_of_residence} onChange={f.set('country_of_residence')} error={f.errors.country_of_residence} />
    </FormDialog>
  );
}

export function EmergencyContactDialog({ person, open, onClose }: DialogProps) {
  const o = person.overview ?? {};
  const save = useSaveProfile(person.id);
  const initial = {
    emergency_contact_name: o.emergency_contact_name ?? '',
    emergency_contact_relationship: o.emergency_contact_relationship ?? '',
    emergency_contact_phone: o.emergency_contact_phone ?? '',
  };
  const had = Boolean(initial.emergency_contact_name || initial.emergency_contact_phone);
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.emergency_contact_name)) e.emergency_contact_name = 'Name is required';
      if (!trim(v.emergency_contact_phone)) e.emergency_contact_phone = 'Phone is required';
      else if (!PHONE.test(trim(v.emergency_contact_phone))) e.emergency_contact_phone = 'Enter a valid phone number, for example +234 801 234 5678';
      return e;
    },
    run: (v) =>
      save.mutateAsync({
        emergency_contact_name: trim(v.emergency_contact_name),
        emergency_contact_relationship: trim(v.emergency_contact_relationship),
        emergency_contact_phone: trim(v.emergency_contact_phone),
      }),
    success: had ? 'Emergency contact saved' : 'Emergency contact added',
    onDone: onClose,
  });
  return (
    <FormDialog name="emergency" open={open} onClose={onClose} title={had ? 'Edit emergency contact' : 'Add emergency contact'} description="Who to call if something happens at work." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="emergency_contact_name" label="Name" required value={f.v.emergency_contact_name} onChange={f.set('emergency_contact_name')} error={f.errors.emergency_contact_name} autoComplete="off" />
      <TextField name="emergency_contact_relationship" label="Relationship" value={f.v.emergency_contact_relationship} onChange={f.set('emergency_contact_relationship')} error={f.errors.emergency_contact_relationship} placeholder="Spouse, parent, friend" autoComplete="off" />
      <TextField name="emergency_contact_phone" label="Phone" type="tel" required value={f.v.emergency_contact_phone} onChange={f.set('emergency_contact_phone')} error={f.errors.emergency_contact_phone} autoComplete="off" />
    </FormDialog>
  );
}

// ---------- Job ----------

export function EditJobDialog({ person, open, onClose }: DialogProps) {
  const j = person.job ?? {};
  const update = useUpdatePerson(person.id);
  const locations = useRefData('locations');
  const costCentres = useRefData('cost-centres');
  const managers = useManagerOptions(open);
  const initial = {
    job_title: j.job_title ?? person.job_title ?? '',
    department_id: person.department_id ?? '',
    grade_id: person.grade_id ?? '',
    location_id: person.location_id ?? '',
    cost_centre_id: person.cost_centre_id ?? '',
    manager_id: j.manager_id ?? person.manager_id ?? '',
    employment_type: j.employment_type ?? person.employment_type ?? '',
    start_date: (j.start_date ?? person.start_date ?? '').slice(0, 10),
    probation_end: (j.probation_end ?? person.probation_end ?? '').slice(0, 10),
  };
  const mgrOptions = useMemo<SearchableOption[]>(() => {
    const list = (managers.data ?? []).filter((m) => m.id !== person.id);
    const out = list.map((m) => ({ value: m.id, label: m.name?.trim() || `${m.first_name} ${m.last_name}`.trim(), hint: m.job_title ?? undefined, keywords: [m.email ?? '', m.employee_no ?? ''].filter(Boolean) }));
    const cur = initial.manager_id;
    if (cur && !out.some((o) => o.value === cur)) out.unshift({ value: cur, label: j.manager_name ?? person.manager_name ?? 'Current manager', hint: undefined, keywords: [] });
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [managers.data, person.id, open]);
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.job_title)) e.job_title = 'Job title is required';
      else if (trim(v.job_title).length > 120) e.job_title = 'Use 120 characters or fewer';
      if (!ISO_DATE.test(v.start_date)) e.start_date = 'Enter the start date';
      if (v.probation_end && !ISO_DATE.test(v.probation_end)) e.probation_end = 'Enter a valid date';
      else if (v.probation_end && ISO_DATE.test(v.start_date) && v.probation_end < v.start_date) e.probation_end = 'Cannot be before the start date';
      return e;
    },
    run: async (v) => {
      const body = diff(v, initial);
      if (Object.keys(body).length === 0) throw new Error('Change at least one detail before saving.');
      await update.mutateAsync(body);
    },
    success: 'Job details saved',
    onDone: onClose,
    fieldMap: { department: 'department_id', grade: 'grade_id', location: 'location_id', cost_centre: 'cost_centre_id' },
  });
  const ended = person.last_day ? `Last working day ${person.last_day}. Change it through Terminate.` : 'Set when you terminate employment.';
  return (
    <FormDialog name="job" open={open} onClose={onClose} title="Edit job details" description="Changes take effect today and are added to the history. Use Promote or Transfer for a dated change." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField name="job_title" label="Job title" required value={f.v.job_title} onChange={f.set('job_title')} error={f.errors.job_title} className="sm:col-span-2" />
        <PickField kind="department" name="department_id" label="Department" value={f.v.department_id} onChange={f.set('department_id')} error={f.errors.department_id} clearable />
        <PickField kind="grade" name="grade_id" label="Grade and level" value={f.v.grade_id} onChange={f.set('grade_id')} error={f.errors.grade_id} clearable hint="The level comes with the grade." />
        <SearchPick name="location_id" label="Location" value={f.v.location_id} onChange={f.set('location_id')} options={(locations.data ?? []).map((l) => ({ value: l.id, label: l.name }))} loading={locations.isLoading} error={f.errors.location_id} placeholder="Select a location" noResultsLabel="No matching location" />
        <SearchPick name="cost_centre_id" label="Cost centre" value={f.v.cost_centre_id} onChange={f.set('cost_centre_id')} options={(costCentres.data ?? []).map((c) => ({ value: c.id, label: c.name, hint: c.code ?? undefined }))} loading={costCentres.isLoading} error={f.errors.cost_centre_id} placeholder="Select a cost centre" noResultsLabel="No matching cost centre" />
        <SearchPick name="manager_id" label="Reports to" value={f.v.manager_id} onChange={f.set('manager_id')} options={mgrOptions} loading={managers.isLoading} error={f.errors.manager_id} placeholder="Select a manager" noResultsLabel="No matching person" />
        <SelectField name="employment_type" label="Employment type" value={f.v.employment_type} onChange={f.set('employment_type')} options={EMPLOYMENT_TYPES} placeholder="Not set" error={f.errors.employment_type} />
        <TextField name="start_date" label="Start date" type="date" required value={f.v.start_date} onChange={f.set('start_date')} error={f.errors.start_date} />
        <TextField name="probation_end" label="Probation ends" type="date" value={f.v.probation_end} onChange={f.set('probation_end')} error={f.errors.probation_end} />
      </div>
      <p className="text-xs text-muted">Entity: {person.entity_name ?? 'not set'}. Use Transfer to move to another entity. End date: {ended}</p>
    </FormDialog>
  );
}

// ---------- Pay ----------

export function BankDialog({ person, open, onClose }: DialogProps) {
  const pay = person.pay;
  const save = useSaveBank(person.id);
  const had = Boolean(pay?.bank_name);
  const initial = {
    bank_name: '',
    bank_code: '',
    account_name: pay?.account_name ?? person.overview?.legal_name ?? person.name ?? '',
    account_number: '',
    currency: pay?.currency ?? '',
  };
  const f = useDialogForm({
    open,
    initial,
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.bank_name)) e.bank_name = 'Bank name is required';
      if (!trim(v.account_name)) e.account_name = 'Account name is required';
      const n = v.account_number.replace(/[\s-]/g, '');
      if (!n) e.account_number = 'Account number is required';
      else if (!/^[0-9A-Za-z]{6,34}$/.test(n)) e.account_number = 'Use 6 to 34 letters or digits';
      if (trim(v.bank_code) && !/^[0-9A-Za-z]{2,12}$/.test(trim(v.bank_code))) e.bank_code = 'Use 2 to 12 letters or digits';
      return e;
    },
    run: (v) =>
      save
        .mutateAsync({
        bank_name: trim(v.bank_name),
        ...(trim(v.bank_code) ? { bank_code: trim(v.bank_code) } : {}),
        account_name: trim(v.account_name),
        account_number: v.account_number.replace(/[\s-]/g, ''),
        ...(v.currency ? { currency: v.currency } : {}),
        })
        .catch((err: unknown) => {
          // The API refuses an account name that does not match the employee: say it in plain words.
          if (isApiError(err) && err.isValidation && err.fieldErrors.account_name)
            throw new ApiError({
              status: err.status,
              code: err.code,
              message: err.message,
              requestId: err.requestId,
              details: { fields: { ...err.fieldErrors, account_name: ACCOUNT_NAME_MISMATCH } },
            });
          throw err;
        }),
    success: had ? 'Bank details changed' : 'Bank details added',
    successDetail: 'A pay run can use the account after 3 working days.',
    onDone: onClose,
  });
  return (
    <FormDialog
      name="bank"
      open={open}
      onClose={onClose}
      title={had ? 'Change bank details' : 'Add bank details'}
      description="The account name must match the employee. A new account is held for 3 working days before a pay run can use it."
      submitLabel="Save bank details"
      loading={f.pending}
      formError={f.formError}
      onSubmit={f.submit}
    >
      <TextField name="bank_name" label="Bank" required value={f.v.bank_name} onChange={f.set('bank_name')} error={f.errors.bank_name} autoComplete="off" />
      <TextField name="bank_code" label="Bank code" value={f.v.bank_code} onChange={f.set('bank_code')} error={f.errors.bank_code} hint="Optional. The bank's CBN code, for example 058. Leave empty if you do not know it." autoComplete="off" inputMode="numeric" />
      <TextField name="account_name" label="Account name" required value={f.v.account_name} onChange={f.set('account_name')} error={f.errors.account_name} hint="As the bank shows it." autoComplete="off" />
      <TextField name="account_number" label="Account number" required value={f.v.account_number} onChange={f.set('account_number')} error={f.errors.account_number} autoComplete="off" inputMode="numeric" hint={pay?.bank_account_masked ? `Replaces ${pay?.bank_account_masked}. The number is stored encrypted.` : 'Stored encrypted.'} />
      <PickField kind="currency" name="currency" label="Currency" value={f.v.currency} onChange={f.set('currency')} error={f.errors.currency} hint="Leave empty to use the pay currency." clearable />
    </FormDialog>
  );
}

export function TaxPensionDialog({ person, open, onClose }: DialogProps) {
  const pay = person.pay;
  const save = useSaveProfile(person.id);
  const f = useDialogForm({
    open,
    initial: { tax_id: '', pension_pin: '' },
    validate: (v) => {
      const e: Errors = {};
      for (const k of ['tax_id', 'pension_pin'] as const) {
        const x = trim(v[k]);
        if (x && (x.length < 4 || x.length > 40)) e[k] = 'Use 4 to 40 characters';
      }
      if (!trim(v.tax_id) && !trim(v.pension_pin)) e.tax_id = 'Enter a tax ID or a pension PIN';
      return e;
    },
    run: (v) => save.mutateAsync({ ...(trim(v.tax_id) ? { tax_id: trim(v.tax_id) } : {}), ...(trim(v.pension_pin) ? { pension_pin: trim(v.pension_pin) } : {}) }),
    success: 'Tax and pension details saved',
    onDone: onClose,
  });
  return (
    <FormDialog name="tax-pension" open={open} onClose={onClose} title="Tax ID and pension PIN" description="Stored encrypted. Only the last 4 characters are shown afterwards." loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextField name="tax_id" label="Tax ID" value={f.v.tax_id} onChange={f.set('tax_id')} error={f.errors.tax_id} hint={pay?.tax_id_masked ? `On file (${pay?.tax_id_masked}). Leave empty to keep it.` : undefined} autoComplete="off" />
      <TextField name="pension_pin" label="Pension PIN" value={f.v.pension_pin} onChange={f.set('pension_pin')} error={f.errors.pension_pin} hint={pay?.pension_pin_masked ? `On file (${pay?.pension_pin_masked}). Leave empty to keep it.` : undefined} autoComplete="off" />
    </FormDialog>
  );
}

// ---------- Documents ----------

export function DocumentDialog({ person, open, onClose }: DialogProps) {
  const upload = useUploadPersonDocument(person.id);
  const fileRef = useRef<File | null>(null);
  const autoName = useRef('');
  const [fileKey, setFileKey] = useState(0);
  const f = useDialogForm({
    open,
    initial: { type: 'other', name: '', expires_at: '', file: '' },
    validate: (v) => {
      const e: Errors = {};
      const file = fileRef.current;
      if (!file) e.file = 'Choose a file to upload';
      else if (!DOC_EXT.test(file.name)) e.file = 'Use a PDF, PNG, JPG, DOC or DOCX file';
      else if (file.size > DOC_MAX_BYTES) e.file = 'The file must be 10 MB or smaller';
      else if (file.size === 0) e.file = 'The file is empty';
      if (v.expires_at && (!ISO_DATE.test(v.expires_at) || Number.isNaN(Date.parse(v.expires_at)))) e.expires_at = 'Enter a valid date';
      if (v.name.length > 200) e.name = 'Use 200 characters or fewer';
      return e;
    },
    run: (v) => upload.mutateAsync({ file: fileRef.current as File, type: v.type, name: v.name, expires_at: v.expires_at }),
    success: 'Document uploaded',
    successDetail: 'Uploaded by HR, so it is marked verified.',
    onDone: onClose,
  });
  useEffect(() => {
    if (open) {
      fileRef.current = null;
      autoName.current = '';
      setFileKey((k) => k + 1);
    }
  }, [open]);
  return (
    <FormDialog name="document" open={open} onClose={onClose} title="Add document" description="PDF, PNG, JPG, DOC or DOCX, up to 10 MB. Documents HR uploads are marked verified." submitLabel="Upload" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <FormField name="file" label="File" required error={f.errors.file}>
        {(p) => (
          <input
            key={fileKey}
            id={p.id}
            name={p.name}
            data-testid={p['data-testid']}
            aria-invalid={p['aria-invalid']}
            aria-describedby={p['aria-describedby']}
            type="file"
            accept=".pdf,.png,.jpg,.jpeg,.doc,.docx"
            className="block min-h-11 w-full rounded-ctl border border-[#D5E2F5] bg-white px-3 py-2 text-sm file:mr-3 file:rounded-ctl file:border-0 file:bg-tint file:px-3 file:py-1.5 file:text-sm file:font-bold file:text-royal"
            onChange={(e) => {
              fileRef.current = e.target.files?.[0] ?? null;
              // follow the file name until the person types their own
              if (fileRef.current && (!f.v.name || f.v.name === autoName.current)) {
                autoName.current = fileRef.current.name.replace(/\.[^.]+$/, '');
                f.set('name')(autoName.current);
              }
            }}
          />
        )}
      </FormField>
      <SelectField name="type" label="Type" required value={f.v.type} onChange={f.set('type')} options={DOC_KINDS} error={f.errors.type} />
      <TextField name="name" label="Name" value={f.v.name} onChange={f.set('name')} error={f.errors.name} hint="Shown in the list. Defaults to the file name." />
      <TextField name="expires_at" label="Expires on" type="date" value={f.v.expires_at} onChange={f.set('expires_at')} error={f.errors.expires_at} hint="Leave empty when it does not expire." />
    </FormDialog>
  );
}

export function RejectDocumentDialog({ person, doc, onClose }: { person: PersonDetail; doc: { id: string; name: string } | null; onClose: () => void }) {
  const act = useDocumentAction(person.id);
  const f = useDialogForm({
    open: doc !== null,
    initial: { reason: '' },
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.reason)) e.reason = 'Give a reason so the employee knows what to fix';
      return e;
    },
    run: (v) => act.mutateAsync({ docId: doc?.id ?? '', action: 'reject', reason: trim(v.reason) }),
    success: 'Document rejected',
    onDone: onClose,
  });
  return (
    <FormDialog name="reject-document" open={doc !== null} onClose={onClose} title={`Reject ${doc?.name ?? 'document'}`} description="The employee is told why." submitLabel="Reject" submitVariant="danger" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextAreaField name="reason" label="Reason" required value={f.v.reason} onChange={f.set('reason')} error={f.errors.reason} />
    </FormDialog>
  );
}

// ---------- History ----------

export function HistoryNoteDialog({ person, open, onClose }: DialogProps) {
  const add = useAddHistoryNote(person.id);
  const f = useDialogForm({
    open,
    initial: { note: '', effective: todayIso() },
    validate: (v) => {
      const e: Errors = {};
      if (!trim(v.note)) e.note = 'Write the note';
      else if (trim(v.note).length > 1000) e.note = 'Use 1000 characters or fewer';
      if (!ISO_DATE.test(v.effective)) e.effective = 'Enter a date';
      else if (v.effective > todayIso()) e.effective = 'A note cannot be dated in the future';
      return e;
    },
    run: (v) => add.mutateAsync({ note: trim(v.note), effective: v.effective }),
    success: 'Note added to the history',
    onDone: onClose,
  });
  return (
    <FormDialog name="history-note" open={open} onClose={onClose} title="Add history note" description="A dated entry in the employment history, visible to HR." submitLabel="Add note" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <TextAreaField name="note" label="Note" required rows={4} value={f.v.note} onChange={f.set('note')} error={f.errors.note} />
      <TextField name="effective" label="Date" type="date" required value={f.v.effective} onChange={f.set('effective')} error={f.errors.effective} />
    </FormDialog>
  );
}

// ---------- Access ----------

export function LoginRolesDialog({ person, userId, current, open, onClose }: DialogProps & { userId: string; current: string[] }) {
  const roles = useRoles();
  const save = useSetLoginRoles(person.id);
  const toast = useToast();
  const [picked, setPicked] = useState<string[]>(current);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  useEffect(() => {
    if (open) {
      setPicked(current);
      setError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const toggle = (k: string) => setPicked((p) => (p.includes(k) ? p.filter((x) => x !== k) : [...p, k]));
  return (
    <FormDialog
      name="roles"
      open={open}
      onClose={onClose}
      title="Sign-in roles"
      description="Replaces the roles this person has. The employee role is always kept."
      loading={pending}
      formError={error}
      onSubmit={async () => {
        setError(null);
        setPending(true);
        try {
          await save.mutateAsync({ userId, roles: picked.filter((k) => k !== 'employee') });
          toast.success('Roles saved');
          onClose();
        } catch (e) {
          setError(isApiError(e) && e.isValidation && Object.values(e.fieldErrors)[0] ? `${e.message}: ${Object.values(e.fieldErrors)[0]}` : errorMessage(e));
        } finally {
          setPending(false);
        }
      }}
    >
      {roles.isLoading ? <p role="status" className="text-sm text-muted">Loading roles</p> : null}
      {roles.isError ? <p role="alert" className="text-sm font-semibold text-bad">{errorMessage(roles.error)}</p> : null}
      <fieldset className="flex flex-col gap-1">
        <legend className="sr-only">Roles</legend>
        {(roles.data ?? []).map((r) => (
          <label key={r.key} className="flex min-h-11 cursor-pointer items-start gap-3 rounded-ctl px-2 py-2 hover:bg-tint">
            <input
              type="checkbox"
              data-testid={`role-${r.key}`}
              className="mt-1 h-4 w-4"
              checked={picked.includes(r.key) || r.key === 'employee'}
              disabled={r.key === 'employee'}
              onChange={() => toggle(r.key)}
            />
            <span className="min-w-0">
              <span className="block text-sm font-bold">{r.name}</span>
              {r.description ? <span className="block text-xs text-muted">{r.description}</span> : null}
            </span>
          </label>
        ))}
      </fieldset>
    </FormDialog>
  );
}

// ---------- other modules ----------

export function AdjustLeaveDialog({ person, open, onClose }: DialogProps) {
  const types = useLeaveTypes(open);
  const adjust = useAdjustLeave(person.id);
  const f = useDialogForm({
    open,
    initial: { type: '', days: '', reason: '' },
    validate: (v) => {
      const e: Errors = {};
      if (!v.type) e.type = 'Choose a leave type';
      const n = Number(v.days);
      if (!v.days.trim() || Number.isNaN(n) || n === 0) e.days = 'Enter the days to add or remove, for example 2 or -1.5';
      else if (Math.abs(n) > 365) e.days = 'Use 365 days or fewer';
      else if ((n * 4) % 1 !== 0) e.days = 'Use whole days, halves or quarters';
      if (!trim(v.reason)) e.reason = 'Give a reason for the audit trail';
      return e;
    },
    run: (v) => adjust.mutateAsync({ employee_id: person.id, type: v.type, days: Number(v.days), reason: trim(v.reason) }),
    success: 'Leave balance adjusted',
    onDone: onClose,
  });
  return (
    <FormDialog name="adjust-leave" open={open} onClose={onClose} title="Adjust leave balance" description="A signed change recorded in the leave ledger. Use a negative number to remove days." submitLabel="Adjust" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <SelectField name="type" label="Leave type" required value={f.v.type} onChange={f.set('type')} placeholder={types.isLoading ? 'Loading' : 'Select a leave type'} options={(types.data ?? []).map((t) => ({ value: t.code, label: t.name }))} error={f.errors.type} />
      <TextField name="days" label="Days" required value={f.v.days} onChange={f.set('days')} error={f.errors.days} inputMode="decimal" placeholder="2 or -1.5" />
      <TextAreaField name="reason" label="Reason" required value={f.v.reason} onChange={f.set('reason')} error={f.errors.reason} />
    </FormDialog>
  );
}

export function AssignDeviceDialog({ person, open, onClose }: DialogProps) {
  const assets = useInStockAssets(open);
  const assign = useAssignAsset(person.id);
  const f = useDialogForm({
    open,
    initial: { asset: '', notes: '' },
    validate: (v) => {
      const e: Errors = {};
      if (!v.asset) e.asset = 'Choose a device';
      if (v.notes.length > 500) e.notes = 'Use 500 characters or fewer';
      return e;
    },
    run: (v) => assign.mutateAsync({ assetId: v.asset, notes: trim(v.notes) }),
    success: 'Device assigned',
    successDetail: 'The employee is asked to acknowledge it.',
    onDone: onClose,
  });
  return (
    <FormDialog name="assign-device" open={open} onClose={onClose} title="Assign device" description="Only devices in stock are listed." submitLabel="Assign" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <SearchPick
        name="asset"
        label="Device"
        required
        value={f.v.asset}
        onChange={f.set('asset')}
        options={(assets.data ?? []).map((a) => ({ value: a.id, label: a.asset_tag, hint: [a.make, a.model].filter(Boolean).join(' ') || (a.type ?? undefined), keywords: [a.type ?? '', a.make ?? '', a.model ?? ''].filter(Boolean) }))}
        loading={assets.isLoading}
        error={f.errors.asset ?? (assets.isError ? errorMessage(assets.error) : undefined)}
        placeholder="Select a device"
        noResultsLabel="No matching device in stock"
      />
      <TextAreaField name="notes" label="Notes" value={f.v.notes} onChange={f.set('notes')} error={f.errors.notes} />
    </FormDialog>
  );
}

export function AssignCourseDialog({ person, open, onClose }: DialogProps) {
  const courses = useCourseOptions(open);
  const assign = useAssignCourse(person.id);
  const f = useDialogForm({
    open,
    initial: { course: '', due_date: '', mandatory: 'no' },
    validate: (v) => {
      const e: Errors = {};
      if (!v.course) e.course = 'Choose a course';
      if (v.due_date && !ISO_DATE.test(v.due_date)) e.due_date = 'Enter a valid date';
      return e;
    },
    run: (v) => assign.mutateAsync({ course_id: v.course, mandatory: v.mandatory === 'yes', ...(v.due_date ? { due_date: v.due_date } : {}) }),
    success: 'Course assigned',
    onDone: onClose,
    fieldMap: { course_id: 'course' },
  });
  return (
    <FormDialog name="assign-course" open={open} onClose={onClose} title="Assign course" description="Only published courses are listed." submitLabel="Assign" loading={f.pending} formError={f.formError} onSubmit={f.submit}>
      <SearchPick name="course" label="Course" required value={f.v.course} onChange={f.set('course')} options={(courses.data ?? []).map((c) => ({ value: c.id, label: c.title }))} loading={courses.isLoading} error={f.errors.course ?? (courses.isError ? errorMessage(courses.error) : undefined)} placeholder="Select a course" noResultsLabel="No matching course" />
      <TextField name="due_date" label="Due date" type="date" value={f.v.due_date} onChange={f.set('due_date')} error={f.errors.due_date} />
      <SelectField name="mandatory" label="Mandatory" value={f.v.mandatory} onChange={f.set('mandatory')} options={[{ value: 'no', label: 'Optional' }, { value: 'yes', label: 'Mandatory' }]} />
    </FormDialog>
  );
}
