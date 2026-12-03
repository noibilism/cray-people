import { z } from 'zod';
import { API_PREFIX, DEV_TENANT, internalApiBase } from '@/lib/config';
import { statusKey, titleCase } from '@/features/workflow/util';
import { oneOf } from '@/lib/schemas';

const s = z.string().nullish();

export const publicVacancySchema = z.object({
  id: z.string(),
  title: z.string(),
  department: s,
  location: s,
  entity_name: s,
  employment_type: s,
  work_mode: s,
  description: s,
  requirements: s,
  posted_at: s,
  closes_at: s,
  tenant_name: s,
});
export type PublicVacancy = z.infer<typeof publicVacancySchema>;
export const publicVacancyList = z.preprocess(
  (v) => (Array.isArray(v) ? { data: v } : v),
  z.object({
    data: z.array(publicVacancySchema),
    tenant: z.object({ name: z.string(), tagline: s }).nullish(),
  }),
);
export const publicVacancyResponse = oneOf(publicVacancySchema);

const SLUG = /^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$/;
const RESERVED_SUBDOMAINS = new Set(['www', 'app', 'api', 'careers', 'admin']);

/**
 * Tenant slug for the public site. Order: `?tenant=` (preview and path-based setups),
 * then the first host label of `<slug>.<domain>`, then the configured default.
 */
export function resolveTenantSlug(input: { host?: string | null; tenant?: string | null }): string {
  const fromQuery = (input.tenant ?? '').trim().toLowerCase();
  if (SLUG.test(fromQuery)) return fromQuery;
  const host = (input.host ?? '').split(':')[0]?.toLowerCase() ?? '';
  const labels = host.split('.').filter(Boolean);
  const first = labels[0] ?? '';
  const hasSubdomain = labels.length >= 3 || (labels.length === 2 && labels[1] === 'localhost');
  if (hasSubdomain && SLUG.test(first) && !RESERVED_SUBDOMAINS.has(first)) return first;
  const fallback = (process.env.NEXT_PUBLIC_DEFAULT_TENANT ?? DEV_TENANT ?? '').trim().toLowerCase();
  return SLUG.test(fallback) ? fallback : 'cray';
}

export type PublicResult<T> = { status: 'ok'; data: T } | { status: 'not_found' } | { status: 'error' };

/** Server-side fetch of the unauthenticated careers API. Never forwards cookies. */
export async function fetchPublic<T>(
  slug: string,
  path: string,
  parse: (json: unknown) => T,
): Promise<PublicResult<T>> {
  try {
    const res = await fetch(`${internalApiBase()}${API_PREFIX}/public/${encodeURIComponent(slug)}${path}`, {
      headers: { Accept: 'application/json' },
      cache: 'no-store',
    });
    if (res.status === 404 || res.status === 403) return { status: 'not_found' };
    if (!res.ok) return { status: 'error' };
    return { status: 'ok', data: parse(await res.json()) };
  } catch {
    return { status: 'error' };
  }
}

export const EMPLOYMENT_LABEL: Record<string, string> = {
  full_time: 'Full time',
  part_time: 'Part time',
  contract: 'Contract',
  internship: 'Internship',
};
export const WORK_MODE_LABEL: Record<string, string> = {
  on_site: 'On site',
  hybrid: 'Hybrid',
  remote: 'Remote',
};

export const employmentLabel = (v: string | null | undefined) =>
  v ? (EMPLOYMENT_LABEL[statusKey(v)] ?? titleCase(v)) : null;
export const workModeLabel = (v: string | null | undefined) =>
  v ? (WORK_MODE_LABEL[statusKey(v)] ?? titleCase(v)) : null;

/** One-line summary like "GPay Instant Solutions · Lagos · Hybrid · Full time". */
export function roleMeta(v: PublicVacancy): string {
  return [v.entity_name, v.location, workModeLabel(v.work_mode), employmentLabel(v.employment_type)]
    .filter(Boolean)
    .join(' · ');
}

const SCHEMA_EMPLOYMENT: Record<string, string> = {
  full_time: 'FULL_TIME',
  part_time: 'PART_TIME',
  contract: 'CONTRACTOR',
  internship: 'INTERN',
};

/** schema.org JobPosting for Google for Jobs. */
export function jobPostingJsonLd(v: PublicVacancy, orgName: string, url: string): Record<string, unknown> {
  const mode = statusKey(v.work_mode ?? '');
  const ld: Record<string, unknown> = {
    '@context': 'https://schema.org',
    '@type': 'JobPosting',
    title: v.title,
    description: [v.description, v.requirements].filter(Boolean).join('\n\n') || v.title,
    identifier: { '@type': 'PropertyValue', name: orgName, value: v.id },
    hiringOrganization: { '@type': 'Organization', name: v.entity_name || orgName },
    employmentType: SCHEMA_EMPLOYMENT[statusKey(v.employment_type ?? '')] ?? 'FULL_TIME',
    directApply: true,
    url,
  };
  if (v.posted_at) ld.datePosted = v.posted_at.slice(0, 10);
  if (v.closes_at) ld.validThrough = v.closes_at;
  if (v.department) ld.occupationalCategory = v.department;
  if (v.location)
    ld.jobLocation = { '@type': 'Place', address: { '@type': 'PostalAddress', addressLocality: v.location } };
  if (mode === 'remote') {
    ld.jobLocationType = 'TELECOMMUTE';
    ld.applicantLocationRequirements = { '@type': 'Country', name: v.location ?? 'Worldwide' };
  }
  return ld;
}

/** Serialise JSON for an inline ld+json block without letting content close the script tag. */
export function safeJson(value: unknown): string {
  return JSON.stringify(value)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026')
    .replaceAll(String.fromCharCode(0x2028), '\\u2028')
    .replaceAll(String.fromCharCode(0x2029), '\\u2029');
}

export const CV_MAX_BYTES = 5 * 1024 * 1024;
export const CV_TYPES: Record<string, string[]> = {
  pdf: ['application/pdf'],
  doc: ['application/msword'],
  docx: ['application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
};

/** Returns an error message, or null when the file looks acceptable. The server re-checks content. */
export function checkCv(
  file: { name: string; size: number; type: string } | null | undefined,
): string | null {
  if (!file) return 'Upload your CV as a PDF or Word file';
  const ext = file.name.split('.').pop()?.toLowerCase() ?? '';
  const allowed = CV_TYPES[ext];
  if (!allowed) return 'CVs must be a PDF or Word document (.pdf, .doc, .docx)';
  if (file.type && !allowed.includes(file.type) && file.type !== 'application/octet-stream')
    return 'That file type does not match its extension';
  if (file.size === 0) return 'That file is empty';
  if (file.size > CV_MAX_BYTES) return 'CVs can be up to 5 MB';
  return null;
}
