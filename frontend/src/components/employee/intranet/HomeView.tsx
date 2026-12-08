'use client';

import Link from 'next/link';
import { Button } from '@/components/ui/Button';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon, type IconName } from '@/components/ui/Icon';
import { Skeleton } from '@/components/ui/Skeleton';
import { Kpi, KpiCell, KpiStrip } from '@/components/ui/Kpi';
import { useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useFeed, useWidgets } from '@/features/intranet/hooks';
import { firstName, greeting, longDate } from '@/features/shared';
import { Composer } from './Composer';
import { FeedCard } from './FeedCard';
import { progressOf, useOnboarding } from '@/features/onboarding/hooks';
import { CareerCard } from '@/components/employee/career/CareerCard';
import { ConnectAppsCard, OnboardingCard, PeopleWidgets, QuickLinks, TasksPanel, useMyTasks } from './HomeWidgets';

const ACTIONS: { label: string; short: string; href: string; icon: IconName; phoneOnly?: boolean }[] = [
  { label: 'Request time off', short: 'Leave', href: '/time-off', icon: 'cal' },
  { label: 'Add expense', short: 'Expense', href: '/expenses', icon: 'card' },
  { label: 'Payslips', short: 'Payslip', href: '/payslips', icon: 'slip', phoneOnly: true },
  { label: 'Directory', short: 'Directory', href: '/directory', icon: 'people', phoneOnly: true },
];

function PayCard() {
  const q = useWidgets();
  const next = q.data?.next_pay_date;
  if (!next) return null;
  const days = Math.max(0, Math.ceil((new Date(next).getTime() - Date.now()) / 86_400_000));
  return (
    <Link
      href="/payslips"
      data-testid="pay-card"
      className="block rounded-card bg-navy p-4 text-white shadow-card md:hidden"
    >
      <p className="text-xs font-bold uppercase tracking-wider text-sky">Next pay day</p>
      <p className="mt-0.5 text-2xl font-extrabold">{formatDate(next)}</p>
      <p className="mt-1 text-[13px] text-sky">
        {days} {days === 1 ? 'day' : 'days'}
        {typeof q.data?.leave_days_left === 'number' ? ` · ${q.data.leave_days_left} days of leave left` : ''}
      </p>
    </Link>
  );
}

function MyNumbers({ tasks }: { tasks: number }) {
  const w = useWidgets().data;
  const ob = progressOf(useOnboarding().data);
  const next = w?.next_pay_date;
  const days = next ? Math.max(0, Math.ceil((new Date(next).getTime() - Date.now()) / 86_400_000)) : null;
  return (
    <KpiStrip min={150} className="hidden md:flex">
      <KpiCell>
        <Kpi flat label="Next pay day" value={next ? formatDate(next, { locale: 'en-GB' }).slice(0, 6) : '-'} sub={days == null ? 'Not scheduled' : `in ${days} ${days === 1 ? 'day' : 'days'}`} />
      </KpiCell>
      <KpiCell>
        <Kpi flat label="Leave left" value={typeof w?.leave_days_left === 'number' ? `${w.leave_days_left} d` : '-'} sub="This year" />
      </KpiCell>
      <KpiCell>
        <Kpi flat label="Needs you" value={tasks} sub={tasks === 1 ? 'task open' : 'tasks open'} color="#F76C6C" />
      </KpiCell>
      {ob.total > 0 && ob.done < ob.total ? (
        <KpiCell>
          <Kpi flat label="Onboarding" value={`${ob.pct}%`} sub={`${ob.done} of ${ob.total} done`} />
        </KpiCell>
      ) : null}
    </KpiStrip>
  );
}

function Feed({ viewerName }: { viewerName: string }) {
  const feed = useFeed({ limit: 10 });
  if (feed.isLoading)
    return (
      <div className="space-y-4" role="status" aria-label="Loading feed">
        <Skeleton className="h-40" />
        <Skeleton className="h-40" />
      </div>
    );
  if (feed.isError)
    return (
      <div className="rounded-card border border-line bg-white">
        <ErrorState
          title="Could not load the feed"
          message={isApiError(feed.error) ? feed.error.message : errorMessage(feed.error)}
          requestId={isApiError(feed.error) ? feed.error.requestId : undefined}
          onRetry={() => feed.refetch()}
        />
      </div>
    );
  const items = feed.data?.pages.flatMap((p) => p.data) ?? [];
  const canPost = feed.data?.pages[0]?.meta?.can_post !== false;
  return (
    <div className="space-y-4">
      {canPost ? <Composer name={viewerName} /> : null}
      {items.length === 0 ? (
        <div className="rounded-card border border-line bg-white">
          <EmptyState
            icon="doc"
            title="No posts yet"
            description="Company news and updates from your colleagues will show up here."
          />
        </div>
      ) : (
        <div data-testid="feed" className="space-y-4">
          {items.map((i) => (
            <FeedCard key={i.id} item={i} viewerName={viewerName} />
          ))}
        </div>
      )}
      {feed.hasNextPage ? (
        <div className="flex justify-center">
          <Button
            variant="outline"
            loading={feed.isFetchingNextPage}
            onClick={() => feed.fetchNextPage()}
            data-testid="btn-load-more"
          >
            Load more
          </Button>
        </div>
      ) : null}
    </div>
  );
}

export function HomeView() {
  const { session } = useSession();
  const name = session?.user.name ?? 'You';
  const { tasks } = useMyTasks();
  const n = tasks.length;
  return (
    <div data-testid="page-home" className="space-y-5">
      <section aria-label="Welcome" className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <p className="text-[13px] font-semibold text-muted">{longDate()}</p>
          <h1 className="text-2xl font-extrabold tracking-tight md:text-[28px]">
            {greeting()}, {firstName(name)}
          </h1>
          <p className="mt-1 text-sm text-muted">
            {n > 0 ? `${n} ${n === 1 ? 'thing needs' : 'things need'} you today.` : 'You are all caught up.'}
          </p>
        </div>
        <nav
          data-testid="quick-actions"
          aria-label="Quick actions"
          className="grid w-full grid-cols-4 gap-2.5 md:flex md:w-auto"
        >
          {ACTIONS.map((a) => (
            <Link
              key={a.href}
              href={a.href}
              prefetch={false}
              className={
                a.phoneOnly
                  ? 'flex min-h-[72px] flex-col items-center justify-center gap-1.5 rounded-xl border border-line bg-white text-xs font-bold md:hidden'
                  : 'flex min-h-[72px] flex-col items-center justify-center gap-1.5 rounded-xl border border-line bg-white text-xs font-bold md:inline-flex md:h-10 md:min-h-0 md:flex-row md:gap-2 md:rounded-ctl md:border-[#D5E2F5] md:bg-white md:px-4 md:text-sm md:shadow-card md:first:border-0 md:first:bg-navy md:first:text-white'
              }
            >
              <Icon name={a.icon} size={18} />
              <span className="md:hidden">{a.short}</span>
              <span className="hidden md:inline">{a.label}</span>
            </Link>
          ))}
        </nav>
      </section>

      <PayCard />
      <MyNumbers tasks={n} />
      <OnboardingCard />
      <ConnectAppsCard />
      <CareerCard />

      <div className="grid grid-cols-1 items-start gap-5 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="order-2 min-w-0 space-y-5 lg:order-1">
          <TasksPanel />
          <section aria-labelledby="updates-h" className="space-y-3">
            <h2 id="updates-h" className="border-b border-line pb-2 text-[15px] font-extrabold tracking-tight">
              Company updates
            </h2>
            <Feed viewerName={name} />
          </section>
        </div>
        <aside className="order-1 space-y-5 lg:order-2">
          <div className="hidden lg:block">
            <QuickLinks />
          </div>
          <PeopleWidgets />
        </aside>
      </div>
    </div>
  );
}
