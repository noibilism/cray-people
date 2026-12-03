import { headers } from 'next/headers';
import { RoleCard } from '@/components/careers/public/RoleCard';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { ButtonLink } from '@/components/ui/Button';
import { fetchPublic, publicVacancyList, resolveTenantSlug } from '@/features/careers/public';

export const metadata = {
  title: 'Careers',
  description: 'Open roles. Apply in about five minutes, no account needed.',
};
export const dynamic = 'force-dynamic';

export default async function CareersPage({ searchParams }: { searchParams: Promise<{ tenant?: string }> }) {
  const sp = await searchParams;
  const h = await headers();
  const explicit = typeof sp.tenant === 'string' ? sp.tenant : null;
  const slug = resolveTenantSlug({ host: h.get('x-forwarded-host') ?? h.get('host'), tenant: explicit });
  const res = await fetchPublic(slug, '/vacancies', (j) => publicVacancyList.parse(j));
  const suffix = explicit ? `?tenant=${encodeURIComponent(slug)}` : '';
  const roles = res.status === 'ok' ? res.data.data : [];
  const org = res.status === 'ok' ? res.data.tenant?.name : null;

  return (
    <div data-testid="page-careers" className="space-y-8">
      <section className="rounded-card bg-navy px-6 py-10 text-white md:px-10 md:py-14">
        <h1 className="max-w-2xl text-[32px] font-extrabold leading-tight tracking-[-0.8px] md:text-[40px]">
          {org ? `Build your career at ${org}` : 'Build your career with us'}
        </h1>
        <p className="mt-3 max-w-xl text-[15px] text-sky">
          {res.status === 'ok'
            ? (res.data.tenant?.tagline ?? 'Find a role that fits, and apply in about five minutes.')
            : 'Find a role that fits, and apply in about five minutes.'}
        </p>
        <div className="mt-6">
          <ButtonLink href="#roles" variant="accent" size="lg">
            See open roles
          </ButtonLink>
        </div>
      </section>

      <section id="roles" aria-labelledby="roles-h" className="scroll-mt-6">
        <div className="mb-4 flex items-baseline justify-between gap-3">
          <h2 id="roles-h" className="text-[22px] font-extrabold tracking-tight">
            Open roles
          </h2>
          {res.status === 'ok' ? (
            <p className="text-sm font-semibold text-muted">
              {roles.length} {roles.length === 1 ? 'role' : 'roles'}
            </p>
          ) : null}
        </div>
        {res.status === 'error' ? (
          <div className="rounded-card border border-line bg-white shadow-card">
            <ErrorState title="Could not load open roles" message="Please refresh the page in a moment." />
          </div>
        ) : res.status === 'not_found' ? (
          <div className="rounded-card border border-line bg-white shadow-card">
            <EmptyState
              icon="building"
              title="We could not find this careers page"
              description="Check the link you were given."
            />
          </div>
        ) : roles.length === 0 ? (
          <div className="rounded-card border border-line bg-white shadow-card">
            <EmptyState
              icon="case"
              title="No open roles right now"
              description="Check back soon. New roles are posted here first."
            />
          </div>
        ) : (
          <ul className="space-y-3">
            {roles.map((v) => (
              <li key={v.id}>
                <RoleCard v={v} href={`/careers/${encodeURIComponent(v.id)}${suffix}`} />
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
