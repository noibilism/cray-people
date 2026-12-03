import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { createRecruitmentHandlers } from '@/mocks/modules/admin-recruitment';
import { setupMockApi } from '@/test/msw';
import {
  checkCv,
  employmentLabel,
  jobPostingJsonLd,
  resolveTenantSlug,
  roleMeta,
  safeJson,
  type PublicVacancy,
} from '@/features/careers/public';
import { ApplyForm } from './ApplyForm';
import { JsonLd } from './JsonLd';
import { RoleCard } from './RoleCard';

const server = setupMockApi();

const vacancy: PublicVacancy = {
  id: 'v1',
  title: 'Backend engineer',
  department: 'Engineering',
  location: 'Lagos',
  entity_name: 'GPay Instant Solutions',
  employment_type: 'full_time',
  work_mode: 'remote',
  description: 'Build <b>rails</b> & more',
  requirements: null,
  posted_at: '2026-11-12T08:00:00Z',
  closes_at: '2026-12-31',
  tenant_name: 'Cray',
};

describe('public careers helpers', () => {
  it('resolves the tenant from query, subdomain or default', () => {
    expect(resolveTenantSlug({ tenant: 'Acme', host: 'cray.example.com' })).toBe('acme');
    expect(resolveTenantSlug({ host: 'acme.cray-people.com' })).toBe('acme');
    expect(resolveTenantSlug({ host: 'acme.localhost:3000' })).toBe('acme');
    expect(resolveTenantSlug({ host: 'www.cray-people.com' })).toBe('cray');
    expect(resolveTenantSlug({ host: 'localhost:3000' })).toBe('cray');
    expect(resolveTenantSlug({ tenant: '../../etc', host: null })).toBe('cray');
  });

  it('builds a JobPosting and escapes script-breaking characters', () => {
    const ld = jobPostingJsonLd(vacancy, 'Cray', 'https://x.test/careers/v1');
    expect(ld).toMatchObject({
      '@type': 'JobPosting',
      title: 'Backend engineer',
      employmentType: 'FULL_TIME',
      jobLocationType: 'TELECOMMUTE',
      datePosted: '2026-11-12',
    });
    const json = safeJson(ld);
    expect(json).not.toContain('<');
    expect(json).not.toContain('&');
    expect(JSON.parse(json).description).toBe('Build <b>rails</b> & more');
    expect(roleMeta(vacancy)).toBe('GPay Instant Solutions · Lagos · Remote · Full time');
    expect(employmentLabel('contract')).toBe('Contract');
  });

  it('checks CV files', () => {
    expect(checkCv(null)).toMatch(/Upload/);
    expect(checkCv({ name: 'cv.exe', size: 10, type: 'application/octet-stream' })).toMatch(/PDF or Word/);
    expect(checkCv({ name: 'cv.pdf', size: 6 * 1024 * 1024, type: 'application/pdf' })).toMatch(/5 MB/);
    expect(checkCv({ name: 'cv.pdf', size: 10, type: 'image/png' })).toMatch(/does not match/);
    expect(checkCv({ name: 'cv.pdf', size: 0, type: 'application/pdf' })).toMatch(/empty/);
    expect(checkCv({ name: 'cv.docx', size: 10, type: '' })).toBeNull();
  });
});

describe('JsonLd and RoleCard', () => {
  it('renders an ld+json script with valid JSON', () => {
    const { container } = render(<JsonLd data={{ a: '</script><script>x' }} />);
    const el = container.querySelector('script[type="application/ld+json"]')!;
    expect(JSON.parse(el.innerHTML)).toEqual({ a: '</script><script>x' });
    expect(el.innerHTML).not.toContain('</script>');
  });

  it('shows a role as a link card', () => {
    render(<RoleCard v={vacancy} href="/careers/v1" />);
    const card = screen.getByTestId('vacancy-card');
    expect(card).toHaveAttribute('href', '/careers/v1');
    expect(card).toHaveTextContent('Backend engineer');
  });
});

const file = (name: string, type: string, body = 'x') => new File([body], name, { type });

describe('ApplyForm', () => {
  const setup = () => render(<ApplyForm tenantSlug="cray" vacancyId="v1" vacancyTitle="Backend engineer" />);

  it('validates required fields and rejects a bad CV type', async () => {
    setup();
    await userEvent.click(screen.getByTestId('btn-apply'));
    expect(screen.getByTestId('error-email')).toBeInTheDocument();
    expect(screen.getByTestId('error-cv')).toBeInTheDocument();
    await userEvent.type(screen.getByTestId('field-first_name'), 'A');
    await userEvent.type(screen.getByTestId('field-last_name'), 'B');
    await userEvent.type(screen.getByTestId('field-email'), 'not-an-email');
    await userEvent.upload(screen.getByTestId('field-cv'), file('cv.exe', 'application/octet-stream'), { applyAccept: false });
    await userEvent.click(screen.getByTestId('btn-apply'));
    expect(screen.getByTestId('error-email')).toHaveTextContent(/valid email/);
    expect(screen.getByTestId('error-cv')).toHaveTextContent(/PDF or Word/);
  });

  it('submits multipart data and shows the success state', async () => {
    let seen: FormData | null = null;
    server.use(
      http.post('*/api/v1/public/cray/vacancies/v1/apply', async ({ request }) => {
        seen = await request.formData();
        return HttpResponse.json({ data: { id: 'x' } }, { status: 201 });
      }),
      ...createRecruitmentHandlers(),
    );
    setup();
    await userEvent.type(screen.getByTestId('field-first_name'), 'Cand');
    await userEvent.type(screen.getByTestId('field-last_name'), 'Idate');
    await userEvent.type(screen.getByTestId('field-email'), 'cand@example.test');
    await userEvent.type(screen.getByTestId('field-phone'), '+2348011111111');
    await userEvent.upload(screen.getByTestId('field-cv'), file('cv.pdf', 'application/pdf', '%PDF-1.4'));
    await userEvent.click(screen.getByTestId('btn-apply'));
    expect(await screen.findByTestId('apply-success')).toHaveTextContent(/Application received/);
    expect(seen).not.toBeNull();
    const fd = seen as unknown as FormData;
    expect(fd.get('email')).toBe('cand@example.test');
    expect((fd.get('cv') as File).size).toBeGreaterThan(0);
    expect(fd.get('website')).toBe('');
  });

  it('pretends to succeed without sending when the honeypot is filled', async () => {
    const hit = vi.fn();
    server.use(http.post('*/api/v1/public/cray/vacancies/v1/apply', () => { hit(); return HttpResponse.json({}, { status: 201 }); }));
    setup();
    await userEvent.type(screen.getByTestId('field-first_name'), 'Bot');
    await userEvent.type(screen.getByTestId('field-last_name'), 'Bot');
    await userEvent.type(screen.getByTestId('field-email'), 'bot@example.test');
    await userEvent.upload(screen.getByTestId('field-cv'), file('cv.pdf', 'application/pdf'));
    await userEvent.type(screen.getByTestId('honeypot'), 'http://spam.test');
    await userEvent.click(screen.getByTestId('btn-apply'));
    expect(await screen.findByTestId('apply-success')).toBeInTheDocument();
    expect(hit).not.toHaveBeenCalled();
  });

  it('maps server field errors and rate limiting', async () => {
    server.use(
      http.post('*/api/v1/public/cray/vacancies/v1/apply', () =>
        HttpResponse.json({ error: { code: 'validation_failed', message: 'Invalid', details: { fields: { email: 'Already applied' } }, request_id: 'r' } }, { status: 422 }),
      ),
    );
    setup();
    await userEvent.type(screen.getByTestId('field-first_name'), 'A');
    await userEvent.type(screen.getByTestId('field-last_name'), 'B');
    await userEvent.type(screen.getByTestId('field-email'), 'a@example.test');
    await userEvent.upload(screen.getByTestId('field-cv'), file('cv.pdf', 'application/pdf'));
    await userEvent.click(screen.getByTestId('btn-apply'));
    await waitFor(() => expect(screen.getByTestId('error-email')).toHaveTextContent('Already applied'));

    server.use(http.post('*/api/v1/public/cray/vacancies/v1/apply', () => HttpResponse.json({ error: { code: 'rate_limited', message: 'slow', request_id: 'r' } }, { status: 429 })));
    await userEvent.click(screen.getByTestId('btn-apply'));
    expect(await screen.findByTestId('form-error')).toHaveTextContent(/Too many applications/);
  });
});
