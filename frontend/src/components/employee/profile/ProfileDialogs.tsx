'use client';

import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Field, Input, Select, Textarea } from '@/components/ui/Form';
import { Modal } from '@/components/ui/Modal';
import { useToast } from '@/components/ui/Toast';
import { ApiError, errorMessage } from '@/lib/errors';
import { useRequestBankChange, useSubmitProfileChanges, useUploadDocument } from '@/features/profile/hooks';
import {
  DOC_EXT,
  DOC_MAX_BYTES,
  DOC_TYPES,
  bankChangeSchema,
  profileChangeSchema,
  type Profile,
} from '@/features/profile/schemas';

type Errors = Record<string, string>;

function zodErrors(issues: { path: PropertyKey[]; message: string }[]): Errors {
  const out: Errors = {};
  for (const i of issues) {
    const k = String(i.path[0] ?? 'form');
    if (!out[k]) out[k] = i.message;
  }
  return out;
}

function FormError({ message }: { message: string | null }) {
  return message ? (
    <div
      role="alert"
      data-testid="form-error"
      className="rounded-ctl border border-[#F5C2C2] bg-bad-bg px-3.5 py-2.5 text-sm font-semibold text-bad"
    >
      {message}
    </div>
  ) : null;
}

function CancelButton({ onClose }: { onClose: () => void }) {
  return (
    <Button type="button" variant="outline" data-testid="btn-cancel" onClick={onClose}>
      Cancel
    </Button>
  );
}

function ProfileChangeForm({ profile, onClose }: { profile: Profile; onClose: () => void }) {
  const toast = useToast();
  const submit = useSubmitProfileChanges();
  const initial = {
    phone: profile.phone ?? '',
    address: profile.address ?? '',
    emergency_contact_name: profile.emergency_contact_name ?? '',
    emergency_contact_phone: profile.emergency_contact_phone ?? '',
  };
  const [v, setV] = useState(initial);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const set = (k: keyof typeof initial) => (e: { target: { value: string } }) =>
    setV((s) => ({ ...s, [k]: e.target.value }));

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    const parsed = profileChangeSchema.safeParse(v);
    if (!parsed.success) {
      setErrors(zodErrors(parsed.error.issues));
      return;
    }
    const changes: Record<string, string> = {};
    for (const k of Object.keys(initial) as (keyof typeof initial)[])
      if (parsed.data[k] !== initial[k]) changes[k] = parsed.data[k];
    if (Object.keys(changes).length === 0) {
      setErrors({});
      setFormError('Change at least one detail before sending.');
      return;
    }
    try {
      const res = await submit.mutateAsync(changes);
      toast.success(
        res.requested > 0 ? 'Sent to HR for checking' : 'Details updated',
        res.requested > 0 ? 'You will be notified when HR has reviewed it.' : undefined,
      );
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.isValidation && Object.keys(err.fieldErrors).length) {
        setErrors(err.fieldErrors);
        setFormError(null);
      } else setFormError(errorMessage(err));
    }
  };

  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-[13px] text-muted">
        Changes to contact and emergency details go to HR for checking before they apply. Job, pay and manager
        are managed by HR.
      </p>
      <FormError message={formError} />
      <Field label="Phone" error={errors.phone}>
        <Input
          data-testid="field-phone"
          type="tel"
          autoComplete="tel"
          value={v.phone}
          onChange={set('phone')}
        />
      </Field>
      <Field label="Home address" error={errors.address}>
        <Textarea data-testid="field-address" rows={2} value={v.address} onChange={set('address')} />
      </Field>
      <Field label="Emergency contact name" error={errors.emergency_contact_name}>
        <Input
          data-testid="field-emergency_contact_name"
          value={v.emergency_contact_name}
          onChange={set('emergency_contact_name')}
        />
      </Field>
      <Field label="Emergency contact phone" error={errors.emergency_contact_phone}>
        <Input
          data-testid="field-emergency_contact_phone"
          type="tel"
          value={v.emergency_contact_phone}
          onChange={set('emergency_contact_phone')}
        />
      </Field>
      <div className="flex flex-wrap justify-end gap-2.5">
        <CancelButton onClose={onClose} />
        <Button type="submit" data-testid="btn-submit" loading={submit.isPending}>
          Send for review
        </Button>
      </div>
    </form>
  );
}

export function ProfileChangeDialog({
  open,
  onClose,
  profile,
}: {
  open: boolean;
  onClose: () => void;
  profile: Profile | undefined;
}) {
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Edit my details"
      description="Some changes need HR approval before they show on your profile."
    >
      <div data-testid="dialog-profile-change">
        {profile ? <ProfileChangeForm profile={profile} onClose={onClose} /> : null}
      </div>
    </Modal>
  );
}

function BankChangeForm({ onClose }: { onClose: () => void }) {
  const toast = useToast();
  const req = useRequestBankChange();
  const [v, setV] = useState({ bank_name: '', account_name: '', account_number: '' });
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const set = (k: keyof typeof v) => (e: { target: { value: string } }) =>
    setV((s) => ({ ...s, [k]: e.target.value }));
  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    const parsed = bankChangeSchema.safeParse(v);
    if (!parsed.success) {
      setErrors(zodErrors(parsed.error.issues));
      return;
    }
    try {
      await req.mutateAsync(parsed.data);
      toast.success('Bank change sent to HR', 'Your current account stays active until HR approves it.');
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.isValidation && Object.keys(err.fieldErrors).length)
        setErrors(err.fieldErrors);
      else setFormError(errorMessage(err));
    }
  };
  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <p className="text-[13px] text-muted">HR verifies new bank details before payroll uses them.</p>
      <FormError message={formError} />
      <Field label="Bank name" required error={errors.bank_name}>
        <Input
          data-testid="field-bank_name"
          value={v.bank_name}
          onChange={set('bank_name')}
          autoComplete="off"
        />
      </Field>
      <Field label="Account name" required error={errors.account_name}>
        <Input
          data-testid="field-account_name"
          value={v.account_name}
          onChange={set('account_name')}
          autoComplete="off"
        />
      </Field>
      <Field label="Account number" required error={errors.account_number}>
        <Input
          data-testid="field-account_number"
          inputMode="numeric"
          value={v.account_number}
          onChange={set('account_number')}
          autoComplete="off"
        />
      </Field>
      <div className="flex flex-wrap justify-end gap-2.5">
        <CancelButton onClose={onClose} />
        <Button type="submit" data-testid="btn-submit" loading={req.isPending}>
          Send for review
        </Button>
      </div>
    </form>
  );
}

export function BankChangeDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Modal open={open} onClose={onClose} title="Request a bank change">
      <div data-testid="dialog-bank-change">
        <BankChangeForm onClose={onClose} />
      </div>
    </Modal>
  );
}

function UploadForm({ onClose }: { onClose: () => void }) {
  const toast = useToast();
  const upload = useUploadDocument();
  const [type, setType] = useState<string>(DOC_TYPES[0].value);
  const [file, setFile] = useState<File | null>(null);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState<string | null>(null);

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    if (!file) return setErrors({ file: 'Choose a file to upload' });
    if (!DOC_EXT.test(file.name)) return setErrors({ file: 'Use a PDF, image or Word file' });
    if (file.size > DOC_MAX_BYTES) return setErrors({ file: 'The file is larger than 10 MB' });
    setErrors({});
    try {
      await upload.mutateAsync({ file, type });
      toast.success('Document uploaded', file.name);
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.isValidation && Object.keys(err.fieldErrors).length)
        setErrors(err.fieldErrors);
      else setFormError(errorMessage(err));
    }
  };
  return (
    <form onSubmit={onSubmit} noValidate className="space-y-4">
      <FormError message={formError} />
      <Field label="Document type" error={errors.type}>
        <Select data-testid="field-type" value={type} onChange={(e) => setType(e.target.value)}>
          {DOC_TYPES.map((t) => (
            <option key={t.value} value={t.value}>
              {t.label}
            </option>
          ))}
        </Select>
      </Field>
      <Field label="File" required hint="PDF, image or Word, up to 10 MB." error={errors.file}>
        <Input
          data-testid="field-file"
          type="file"
          accept=".pdf,.png,.jpg,.jpeg,.doc,.docx"
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
          className="h-auto py-2"
        />
      </Field>
      <div className="flex flex-wrap justify-end gap-2.5">
        <CancelButton onClose={onClose} />
        <Button type="submit" data-testid="btn-submit" loading={upload.isPending}>
          Upload
        </Button>
      </div>
    </form>
  );
}

export function UploadDocumentDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Modal open={open} onClose={onClose} title="Upload a document">
      <div data-testid="dialog-document-upload">
        <UploadForm onClose={onClose} />
      </div>
    </Modal>
  );
}
