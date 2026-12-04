'use client';

import Link from 'next/link';
import { Avatar } from '@/components/ui/Avatar';
import { Chip } from '@/components/ui/Chip';
import { EmptyState } from '@/components/ui/EmptyState';
import { Icon, type IconName } from '@/components/ui/Icon';
import { Panel } from '@/components/ui/Card';
import { Progress } from '@/components/ui/Progress';
import { Skeleton } from '@/components/ui/Skeleton';
import { formatDate } from '@/lib/format';
import { useMyApps } from '@/features/app-linking/hooks';
import { isConnected } from '@/features/app-linking/schemas';
import { progressOf, useOnboarding } from '@/features/onboarding/hooks';
import { usePolicies } from '@/features/policies/hooks';
import { useWidgets } from '@/features/intranet/hooks';
import { internalHref } from '@/features/shared';

export interface HomeTask {
  id: string;
  title: string;
  due: string | null;
  href: string;
}

/** Everything that needs the employee: onboarding steps, policies to sign, plus tasks other modules report. */
export function useMyTasks(): { tasks: HomeTask[]; loading: boolean } {
  const widgets = useWidgets();
  const onboarding = useOnboarding();
  const policies = usePolicies({ q: '', category: '' });
  const tasks: HomeTask[] = [];
  for (const t of widgets.data?.tasks ?? [])
    tasks.push({ id: `w-${t.id}`, title: t.title, due: t.due ?? null, href: internalHref(t.href) ?? '/' });
  for (const t of onboarding.data?.tasks ?? [])
    if (!t.complete) tasks.push({ id: `o-${t.id}`, title: t.title, due: t.due_date, href: '/onboarding' });
  for (const p of policies.data?.data ?? [])
    if (p.state === 'pending')
      tasks.push({
        id: `p-${p.id}`,
        title: `Read and sign: ${p.title}`,
        due: p.due_date ?? null,
        href: `/policies?doc=${encodeURIComponent(p.id)}`,
      });
  tasks.sort((a, b) => (a.due ?? '9999').localeCompare(b.due ?? '9999'));
  const seen = new Set<string>();
  const unique = tasks.filter((t) => {
    const k = t.title.trim().toLowerCase();
    if (seen.has(k)) return false;
    seen.add(k);
    return true;
  });
  return { tasks: unique, loading: widgets.isLoading || onboarding.isLoading || policies.isLoading };
}

export const DEFAULT_LINKS: { label: string; href: string; icon: IconName }[] = [
  { label: 'Payslips', href: '/payslips', icon: 'slip' },
  { label: 'Time off', href: '/time-off', icon: 'cal' },
  { label: 'Policies', href: '/policies', icon: 'lib' },
  { label: 'Directory', href: '/directory', icon: 'people' },
  { label: 'My devices', href: '/devices', icon: 'laptop' },
  { label: 'HMO', href: '/benefits', icon: 'heart' },
];

export function QuickLinks() {
  return (
    <Panel title="Quick links" headingLevel={3}>
      <ul data-testid="quick-links" className="grid grid-cols-3 gap-2.5">
        {DEFAULT_LINKS.map((l) => (
          <li key={l.href}>
            <Link
              href={l.href}
              prefetch={false}
              className="flex min-h-[72px] flex-col items-center justify-center gap-1.5 rounded-xl border border-line bg-page px-1 py-2 text-center text-xs font-bold hover:bg-tint"
            >
              <Icon name={l.icon} className="text-royal" />
              {l.label}
            </Link>
          </li>
        ))}
      </ul>
    </Panel>
  );
}

export function TasksPanel() {
  const { tasks, loading } = useMyTasks();
  return (
    <Panel
      title="Needs your action"
      headingLevel={3}

      actions={tasks.length ? <Chip kind="warn">{tasks.length}</Chip> : null}
    >
      {loading ? (
        <div className="space-y-2" role="status" aria-label="Loading tasks">
          <Skeleton className="h-9" />
          <Skeleton className="h-9" />
        </div>
      ) : tasks.length === 0 ? (
        <p className="text-sm text-muted">Nothing is waiting on you. Nice work.</p>
      ) : (
        <ul data-testid="my-tasks" className="divide-y divide-soft">
          {tasks.slice(0, 6).map((t) => (
            <li key={t.id}>
              <Link
                href={t.href}
                className="flex min-h-11 items-center justify-between gap-3 py-2 text-sm font-semibold hover:text-royal"
              >
                <span className="min-w-0 flex-1 truncate">{t.title}</span>
                <span className="flex-none text-xs text-muted">
                  {t.due ? formatDate(t.due, { locale: 'en-GB' }).slice(0, 6) : ''}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

export function OnboardingCard() {
  const q = useOnboarding();
  const { total, done, pct } = progressOf(q.data);
  if (!q.data || total === 0 || done === total) return null;
  return (
    <section
      data-testid="onboarding-card"
      aria-label="Your onboarding"
      className="rounded-card border border-line bg-navy p-5 text-white shadow-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-[17px] font-extrabold">Welcome aboard. Finish your onboarding</p>
          <p className="mt-0.5 text-[13px] text-sky">
            {done} of {total} tasks done
          </p>
        </div>
        <Link
          href="/onboarding"
          className="inline-flex h-10 items-center rounded-ctl bg-yellow px-4 text-sm font-extrabold text-navy hover:brightness-95"
        >
          Continue
        </Link>
      </div>
      <Progress value={pct} label="Onboarding progress" color="#F6CD58" className="mt-3 !bg-white/20" />
    </section>
  );
}

/** Prompt to link work accounts. Hidden while loading, on error, with no apps, or when all are connected. */
export function ConnectAppsCard() {
  const q = useMyApps();
  const apps = (q.data ?? []).filter((a) => a.available);
  const done = apps.filter(isConnected).length;
  if (apps.length === 0 || done === apps.length) return null;
  return (
    <section
      data-testid="connect-apps-card"
      aria-label="Connect your apps"
      className="rounded-card border border-line bg-white p-5 shadow-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-[17px] font-extrabold">Connect your apps</p>
          <p className="mt-0.5 text-[13px] text-muted">
            {done} of {apps.length} connected. Link the accounts you already use at work.
          </p>
        </div>
        <Link
          href="/apps"
          className="inline-flex h-10 items-center rounded-ctl bg-navy px-4 text-sm font-extrabold text-white hover:brightness-110"
        >
          Connect apps
        </Link>
      </div>
      <Progress value={done} max={apps.length} label="Apps connected" className="mt-3" />
    </section>
  );
}

const EMOJI: Record<string, string> = { birthday: '🎂', anniversary: '⭐', new_joiner: '🎉', joined: '🎉' };

export function PeopleWidgets() {
  const q = useWidgets();
  const w = q.data;
  const loading = q.isLoading;
  const list = (
    rows: { id: string; name: string; sub: string; src?: string | null; right?: string }[],
    empty: string,
  ) =>
    rows.length === 0 ? (
      <p className="text-sm text-muted">{empty}</p>
    ) : (
      <ul className="space-y-2.5">
        {rows.map((r) => (
          <li key={r.id} className="flex items-center gap-3">
            <Avatar name={r.name} src={r.src} size={34} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-bold">{r.name}</p>
              <p className="truncate text-xs text-muted">{r.sub}</p>
            </div>
            {r.right ? (
              <span aria-hidden="true" className="text-lg">
                {r.right}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    );
  const sk = <Skeleton className="h-24" />;
  return (
    <>
      <Panel title="Celebrations" description="This week" headingLevel={3}>
        {loading ? (
          sk
        ) : q.isError ? (
          <EmptyState icon="info" title="Not available right now" className="py-4" />
        ) : (
          <div data-testid="celebrations">
            {list(
              (w?.celebrations ?? []).map((c) => ({
                id: c.id + c.kind,
                name: c.name,
                sub: c.label,
                src: c.avatar_url,
                right: EMOJI[c.kind] ?? '🎉',
              })),
              'No celebrations this week.',
            )}
          </div>
        )}
      </Panel>
      <Panel title="New joiners" headingLevel={3}>
        {loading
          ? sk
          : list(
              (w?.new_joiners ?? []).map((j) => ({
                id: j.id,
                name: j.name,
                sub: [j.title, j.location].filter(Boolean).join(' · '),
                src: j.avatar_url,
              })),
              'No new joiners this month.',
            )}
      </Panel>
      <Panel title="Who is out" description="This week" headingLevel={3}>
        {loading
          ? sk
          : list(
              (w?.out_today ?? []).map((o) => ({ id: o.id, name: o.name, sub: o.label, src: o.avatar_url })),
              'Everyone is in.',
            )}
      </Panel>
    </>
  );
}
