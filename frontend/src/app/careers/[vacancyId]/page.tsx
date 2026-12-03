import type { Metadata } from 'next';
import { headers } from 'next/headers';
import Link from 'next/link';
import { notFound } from 'next/navigation';
import { ApplyForm } from '@/components/careers/public/ApplyForm';
import { JsonLd } from '@/components/careers/public/JsonLd';
import { Card } from '@/components/ui/Card';
import { ErrorState } from '@/components/ui/EmptyState';
import {
  fetchPublic,
  jobPostingJsonLd,
  publicVacancyResponse,
  resolveTenantSlug,
  roleMeta,
  type PublicVacancy,
} from '@/features/careers/public';

export const dynamic = 'force-dynamic';

type Params = { params: Promise<{ vacancyId: string }>; searchParams: Promise<{ tenant?: string }> };

async function load(p: Params) {
  const { vacancyId } = await p.params;
  const sp = await p.searchParams;
  const h = await headers();
  const explicit = typeof sp.tenant === 'string' ? sp.tenant : null;
  const slug = resolveTenantSlug({ host: h.get('x-forwarded-host') ?? h.get('host'), tenant: explicit });
  const res = await fetchPublic<PublicVacancy>(slug, `/vacancies/${encodeURIComponent(vacancyId)}`, (j) =>
    publicVacancyResponse.parse(j),
  );
  const origin = `${h.get('x-forwarded-proto') ?? 'https'}://${h.get('x-forwarded-host') ?? h.get('host') ?? ''}`;
  return { slug, res, explicit, vacancyId, origin };
}

export async function generateMetadata(p: Params): Promise<Metadata> {
  const { res } = await load(p);
  if (res.status !== 'ok') return { title: 'Role not found', robots: { index: false } };
  const v = res.data;
  const description = (v.description ?? roleMeta(v)).replace(/\s+/g, ' ').slice(0, 160);
  return {
    title: v.title,
    description,
    openGraph: { title: `${v.title} | Careers`, description, type: 'website' },
    robots: { index: true, follow: true },
  };
}

export default async function RolePage(p: Params) {
  const { slug, res, explicit, vacancyId, origin } = await load(p);
  if (res.status === 'not_found') notFound();
  if (res.status === 'error')
    return (
      <div data-testid="page-careers-detail">
        <Card>
          <ErrorState title="Could not load this role" message="Please refresh the page in a moment." />
        </Card>
      </div>
    );
  const v = res.data;
  const back = explicit ? `/careers?tenant=${encodeURIComponent(slug)}` : '/careers';
  const org = v.tenant_name ?? v.entity_name ?? 'Careers';
  return (
    <div data-testid="page-careers-detail" className="space-y-6">
      <JsonLd data={jobPostingJsonLd(v, org, `${origin}/careers/${encodeURIComponent(vacancyId)}`)} />
      <Link href={back} className="text-sm font-bold text-royal hover:underline">
        All open roles
      </Link>
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_420px]">
        <article className="min-w-0 space-y-5">
          <header>
            <h1 className="text-[32px] font-extrabold leading-tight tracking-[-0.8px]">{v.title}</h1>
            <p className="mt-2 text-sm text-muted">{roleMeta(v)}</p>
          </header>
          {v.description ? (
            <section aria-labelledby="about-h">
              <h2 id="about-h" className="mb-2 text-lg font-extrabold">
                About the role
              </h2>
              <p className="whitespace-pre-line text-[15px] leading-relaxed">{v.description}</p>
            </section>
          ) : null}
          {v.requirements ? (
            <section aria-labelledby="req-h">
              <h2 id="req-h" className="mb-2 text-lg font-extrabold">
                What we look for
              </h2>
              <p className="whitespace-pre-line text-[15px] leading-relaxed">{v.requirements}</p>
            </section>
          ) : null}
        </article>
        <Card className="lg:sticky lg:top-6">
          <h2 className="text-xl font-extrabold tracking-tight">Apply: {v.title}</h2>
          <p className="mb-5 mt-1 text-sm text-muted">About 5 minutes. No account needed.</p>
          <ApplyForm tenantSlug={slug} vacancyId={vacancyId} vacancyTitle={v.title} />
        </Card>
      </div>
    </div>
  );
}
