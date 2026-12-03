'use client';

import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/Button';
import { Icon } from '@/components/ui/Icon';
import { Input, useFieldProps } from '@/components/ui/Form';
import { api } from '@/lib/api';
import { ApiError, errorMessage } from '@/lib/errors';
import { checkCv } from '@/features/careers/public';
import { newKey, splitApiError } from '@/features/workflow/util';
import { FormField } from '@/components/admin/workflow/dialogs';

const EMAIL = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;
const PHONE = /^\+?[0-9 ()-]{7,20}$/;

function FileInput({ onFile, accept }: { onFile: (f: File | null) => void; accept: string }) {
  const f = useFieldProps();
  return (
    <input
      {...f}
      data-testid="field-cv"
      type="file"
      accept={accept}
      onChange={(e) => onFile(e.target.files?.[0] ?? null)}
      className="block w-full cursor-pointer rounded-ctl border border-[#D5E2F5] bg-white text-sm file:mr-3 file:h-10 file:cursor-pointer file:border-0 file:bg-tint file:px-4 file:font-bold file:text-royal"
    />
  );
}

/** Public application form. No account, multipart upload, honeypot field for bots. */
export function ApplyForm({
  tenantSlug,
  vacancyId,
  vacancyTitle,
}: {
  tenantSlug: string;
  vacancyId: string;
  vacancyTitle: string;
}) {
  const [f, setF] = useState({ first_name: '', last_name: '', email: '', phone: '', location: '', website: '' });
  const [cv, setCv] = useState<File | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const set = (k: keyof typeof f, v: string) => setF((p) => ({ ...p, [k]: v }));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const errs: Record<string, string> = {};
    if (!f.first_name.trim()) errs.first_name = 'Enter your first name';
    if (!f.last_name.trim()) errs.last_name = 'Enter your last name';
    if (!f.email.trim()) errs.email = 'Enter your email address';
    else if (!EMAIL.test(f.email.trim())) errs.email = 'Enter a valid email address';
    if (f.phone.trim() && !PHONE.test(f.phone.trim())) errs.phone = 'Enter a phone number like +2348012345678';
    const cvError = checkCv(cv);
    if (cvError) errs.cv = cvError;
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length) return;

    // A filled honeypot means a bot. Look successful and send nothing.
    if (f.website.trim()) {
      setDone(true);
      return;
    }
    const fd = new FormData();
    fd.set('first_name', f.first_name.trim());
    fd.set('last_name', f.last_name.trim());
    fd.set('email', f.email.trim());
    if (f.phone.trim()) fd.set('phone', f.phone.trim());
    if (f.location.trim()) fd.set('location', f.location.trim());
    if (cv) fd.set('cv', cv);
    fd.set('website', '');
    setBusy(true);
    try {
      await api.request(`/public/${encodeURIComponent(tenantSlug)}/vacancies/${encodeURIComponent(vacancyId)}/apply`, {
        method: 'POST',
        formData: fd,
        idempotencyKey: newKey(),
      });
      setDone(true);
    } catch (err) {
      if (err instanceof ApiError && err.status === 429) setFormError('Too many applications from this connection. Please try again in a few minutes.');
      else {
        const s = splitApiError(err);
        setErrors(s.fields);
        setFormError(s.form ?? errorMessage(err));
      }
    } finally {
      setBusy(false);
    }
  };

  if (done)
    return (
      <div data-testid="apply-success" role="status" className="rounded-card border border-good-dot bg-good-bg p-6 text-good">
        <div className="flex items-start gap-3">
          <Icon name="check" size={22} className="mt-0.5 flex-none" strokeWidth={3} />
          <div>
            <h2 className="text-lg font-extrabold">Application received</h2>
            <p className="mt-1 text-sm">
              Thank you for applying for {vacancyTitle}. We will email you at the address you gave when there is news.
            </p>
          </div>
        </div>
      </div>
    );

  return (
    <form data-testid="apply-form" noValidate onSubmit={submit} aria-label={`Apply: ${vacancyTitle}`} className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField name="first_name" label="First name" required error={errors.first_name}>
          <Input data-testid="field-first_name" autoComplete="given-name" value={f.first_name} onChange={(e) => set('first_name', e.target.value)} />
        </FormField>
        <FormField name="last_name" label="Last name" required error={errors.last_name}>
          <Input data-testid="field-last_name" autoComplete="family-name" value={f.last_name} onChange={(e) => set('last_name', e.target.value)} />
        </FormField>
      </div>
      <FormField name="email" label="Email" required error={errors.email}>
        <Input data-testid="field-email" type="email" autoComplete="email" value={f.email} onChange={(e) => set('email', e.target.value)} />
      </FormField>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField name="phone" label="Phone" error={errors.phone}>
          <Input data-testid="field-phone" type="tel" autoComplete="tel" value={f.phone} onChange={(e) => set('phone', e.target.value)} />
        </FormField>
        <FormField name="location" label="Current location" error={errors.location}>
          <Input data-testid="field-location" autoComplete="address-level2" value={f.location} onChange={(e) => set('location', e.target.value)} />
        </FormField>
      </div>
      <FormField name="cv" label="Upload your CV" required hint="PDF or Word, up to 5 MB." error={errors.cv}>
        <FileInput accept=".pdf,.doc,.docx" onFile={setCv} />
      </FormField>
      {/* Honeypot: hidden from people and assistive tech, bots fill it. */}
      <div aria-hidden="true" className="absolute -left-[9999px] h-0 w-0 overflow-hidden">
        <label>
          Leave this field empty
          <input type="text" name="website" tabIndex={-1} autoComplete="off" value={f.website} onChange={(e) => set('website', e.target.value)} data-testid="honeypot" />
        </label>
      </div>
      <p className="text-xs text-muted">
        We keep your details only to consider you for roles with us, as the Nigeria Data Protection Act requires. You can ask us to delete them at any time.
      </p>
      {formError ? (
        <p data-testid="form-error" role="alert" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">
          {formError}
        </p>
      ) : null}
      <Button type="submit" size="lg" data-testid="btn-apply" loading={busy}>
        Submit application
      </Button>
    </form>
  );
}
