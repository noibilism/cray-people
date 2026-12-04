import { z } from 'zod';

const id = z.union([z.string(), z.number()]).transform(String);

export const profileSchema = z
  .object({
    id: id.nullish(),
    employee_number: z.string().nullish(),
    name: z.string().nullish(),
    legal_name: z.string().nullish(),
    preferred_name: z.string().nullish(),
    first_name: z.string().nullish(),
    last_name: z.string().nullish(),
    email: z.string().nullish(),
    phone: z.string().nullish(),
    date_of_birth: z.string().nullish(),
    address: z.string().nullish(),
    emergency_contact_name: z.string().nullish(),
    emergency_contact_phone: z.string().nullish(),
    emergency_contact_relationship: z.string().nullish(),
    title: z.string().nullish(),
    job_title: z.string().nullish(),
    department: z.union([z.string(), z.object({ name: z.string() }).transform((o) => o.name)]).nullish(),
    department_path: z.string().nullish(),
    entity: z.union([z.string(), z.object({ name: z.string() }).transform((o) => o.name)]).nullish(),
    location: z.string().nullish(),
    country: z.string().nullish(),
    grade: z.string().nullish(),
    employment_type: z.string().nullish(),
    manager_name: z.string().nullish(),
    start_date: z.string().nullish(),
    probation_ends: z.string().nullish(),
    avatar_url: z.string().nullish(),
    gender: z.string().nullish(),
    marital_status: z.string().nullish(),
    nationality: z.string().nullish(),
    state_of_origin: z.string().nullish(),
    lga: z.string().nullish(),
    alternate_phone: z.string().nullish(),
    city: z.string().nullish(),
    state: z.string().nullish(),
    country_of_residence: z.string().nullish(),
    next_of_kin_name: z.string().nullish(),
    next_of_kin_relationship: z.string().nullish(),
    next_of_kin_phone: z.string().nullish(),
    next_of_kin_address: z.string().nullish(),
  })
  .transform((p) => ({
    id: p.id ?? null,
    employee_number: p.employee_number ?? null,
    name: p.preferred_name || p.name || [p.first_name, p.last_name].filter(Boolean).join(' ') || 'You',
    legal_name: p.legal_name ?? p.name ?? null,
    email: p.email ?? null,
    phone: p.phone ?? null,
    date_of_birth: p.date_of_birth ?? null,
    address: p.address ?? null,
    emergency_contact_name: p.emergency_contact_name ?? null,
    emergency_contact_phone: p.emergency_contact_phone ?? null,
    emergency_contact_relationship: p.emergency_contact_relationship ?? null,
    title: p.title ?? p.job_title ?? null,
    department: p.department ?? null,
    department_path: p.department_path ?? p.department ?? null,
    entity: p.entity ?? null,
    location: p.location ?? null,
    country: p.country ?? null,
    grade: p.grade ?? null,
    employment_type: p.employment_type ?? null,
    manager_name: p.manager_name ?? null,
    start_date: p.start_date ?? null,
    probation_ends: p.probation_ends ?? null,
    avatar_url: p.avatar_url ?? null,
    gender: p.gender ?? null,
    marital_status: p.marital_status ?? null,
    nationality: p.nationality ?? null,
    state_of_origin: p.state_of_origin ?? null,
    lga: p.lga ?? null,
    alternate_phone: p.alternate_phone ?? null,
    city: p.city ?? null,
    state: p.state ?? null,
    country_of_residence: p.country_of_residence ?? null,
    next_of_kin_name: p.next_of_kin_name ?? null,
    next_of_kin_relationship: p.next_of_kin_relationship ?? null,
    next_of_kin_phone: p.next_of_kin_phone ?? null,
    next_of_kin_address: p.next_of_kin_address ?? null,
  }));
export type Profile = z.infer<typeof profileSchema>;

export const documentSchema = z
  .object({
    id,
    name: z.string(),
    type: z.string().nullish(),
    status: z.string().nullish(),
    expires_at: z.string().nullish(),
    uploaded_at: z.string().nullish(),
    download_url: z.string().nullish(),
  })
  .transform((d) => ({
    id: d.id,
    name: d.name,
    type: d.type ?? null,
    status: d.status ?? null,
    expires_at: d.expires_at ?? null,
    uploaded_at: d.uploaded_at ?? null,
    download_url: d.download_url ?? null,
  }));
export type MyDocument = z.infer<typeof documentSchema>;

export const bankSchema = z
  .object({
    bank_name: z.string().nullish(),
    account_name: z.string().nullish(),
    account_number_masked: z.string().nullish(),
    account_number: z.string().nullish(),
    currency: z.string().nullish(),
    updated_at: z.string().nullish(),
    on_hold: z.boolean().nullish(),
    effective_from: z.string().nullish(),
  })
  .nullable()
  .transform((b) =>
    b
      ? {
          bank_name: b.bank_name ?? null,
          account_name: b.account_name ?? null,
          masked: maskAccount(b.account_number_masked ?? b.account_number ?? null),
          currency: b.currency ?? null,
          updated_at: b.updated_at ?? null,
          on_hold: b.on_hold === true,
          effective_from: b.effective_from ?? null,
        }
      : null,
  );
export type Bank = z.infer<typeof bankSchema>;

/** Never show more than the last four digits, whatever the API sends. */
export function maskAccount(v: string | null): string | null {
  if (!v) return null;
  const digits = v.replace(/\D/g, '');
  if (digits.length < 4) return '****';
  return `****${digits.slice(-4)}`;
}

export const changeRequestSchema = z
  .object({
    id,
    field: z.string(),
    label: z.string().nullish(),
    old_value: z.string().nullish(),
    new_value: z.string().nullish(),
    value: z.string().nullish(),
    status: z.string().default('pending'),
    created_at: z.string().nullish(),
    decided_at: z.string().nullish(),
    reason: z.string().nullish(),
  })
  .transform((c) => ({
    id: c.id,
    field: c.field,
    label: c.label ?? FIELD_LABELS[c.field] ?? c.field.replace(/_/g, ' '),
    old_value: c.old_value ?? null,
    new_value: c.new_value ?? c.value ?? null,
    status: c.status.toLowerCase(),
    created_at: c.created_at ?? null,
    decided_at: c.decided_at ?? null,
    reason: c.reason ?? null,
  }));
export type ChangeRequest = z.infer<typeof changeRequestSchema>;

export const FIELD_LABELS: Record<string, string> = {
  phone: 'Phone',
  address: 'Home address',
  emergency_contact_name: 'Emergency contact',
  emergency_contact_phone: 'Emergency contact phone',
  legal_name: 'Legal name',
  bank_account: 'Bank account',
  gender: 'Gender',
  marital_status: 'Marital status',
  nationality: 'Nationality',
  state_of_origin: 'State of origin',
  lga: 'Local government area',
  alternate_phone: 'Alternate phone',
  city: 'City',
  state: 'State',
  country_of_residence: 'Country of residence',
  next_of_kin_name: 'Next of kin name',
  next_of_kin_relationship: 'Next of kin relationship',
  next_of_kin_phone: 'Next of kin phone',
  next_of_kin_address: 'Next of kin address',
};

/**
 * Bio data an employee can see and ask to change. Blood group and genotype are HR only and never appear here.
 * Every change goes to HR as a change request.
 */
export const BIO_FIELDS = [
  'gender',
  'marital_status',
  'nationality',
  'state_of_origin',
  'lga',
  'alternate_phone',
  'city',
  'state',
  'country_of_residence',
  'next_of_kin_name',
  'next_of_kin_relationship',
  'next_of_kin_phone',
  'next_of_kin_address',
] as const;
export type BioField = (typeof BIO_FIELDS)[number];

export const BIO_PHONE = /^\+?[0-9][0-9 ()-]{5,30}$/;
export const BIO_COUNTRY = /^[A-Za-z]{2}$/;

/** Fields HR must check before they apply. Everything else is patched directly. */
export const SENSITIVE_FIELDS = new Set([
  'address',
  'emergency_contact_name',
  'emergency_contact_phone',
  'legal_name',
  'date_of_birth',
  'bank_account',
]);

export const bankChangeSchema = z.object({
  bank_name: z.string().trim().min(2, 'Enter the bank name'),
  account_name: z.string().trim().min(2, 'Enter the account name'),
  account_number: z
    .string()
    .trim()
    .regex(/^\d{6,20}$/, 'Enter 6 to 20 digits'),
});

export const profileChangeSchema = z.object({
  phone: z
    .string()
    .trim()
    .max(32)
    .regex(/^[+\d][\d\s()-]{5,}$|^$/, 'Enter a valid phone number'),
  address: z.string().trim().max(300),
  emergency_contact_name: z.string().trim().max(120),
  emergency_contact_phone: z
    .string()
    .trim()
    .max(32)
    .regex(/^[+\d][\d\s()-]{5,}$|^$/, 'Enter a valid phone number'),
});
export type ProfileChange = z.infer<typeof profileChangeSchema>;

export const DOC_TYPES = [
  { value: 'government_id', label: 'Government ID' },
  { value: 'certificate', label: 'Professional certificate' },
  { value: 'contract', label: 'Employment contract' },
  { value: 'other', label: 'Other' },
] as const;
export const DOC_MAX_BYTES = 10 * 1024 * 1024;
export const DOC_EXT = /\.(pdf|png|jpe?g|docx?)$/i;
