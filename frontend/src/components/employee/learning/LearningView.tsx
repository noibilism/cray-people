'use client';

import Link from 'next/link';
import { useMemo, useState } from 'react';
import {
  Button,
  Card,
  Chip,
  EmptyState,
  Kpi,
  KpiGrid,
  PageHeader,
  Panel,
  Progress,
  SearchInput,
  Select,
  useToast,
} from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { downloadCertificate, useCatalogue, useEnrolAny, useMyLearning } from '@/features/learning/hooks';
import type { Certificate, CourseSummary } from '@/features/learning/schemas';

export function MandatoryBadge({ due }: { due?: string | null }) {
  return (
    <span data-testid="badge-mandatory">
      <Chip kind="bad">Mandatory{due ? `, due ${formatDate(due)}` : ''}</Chip>
    </span>
  );
}

export function CourseCard({ c, action }: { c: CourseSummary; action?: React.ReactNode }) {
  const done = c.status === 'completed';
  return (
    <div className="relative flex h-full flex-col rounded-card border border-line bg-white p-4 shadow-card focus-within:outline focus-within:outline-[3px] focus-within:outline-offset-2 focus-within:outline-royal hover:border-royal">
      <Link
        href={`/learning/${c.id}`}
        data-testid="course-card"
        className="flex flex-1 flex-col gap-1.5 outline-none after:absolute after:inset-0 after:content-['']"
      >
        <div className="flex flex-wrap items-center gap-1.5">
          {c.mandatory ? (
            <MandatoryBadge due={done ? null : c.dueDate} />
          ) : (
            <Chip kind="neutral">Optional</Chip>
          )}
          {done ? <Chip kind="good">Complete</Chip> : null}
        </div>
        <h3 className="break-words text-[15px] font-extrabold">{c.title}</h3>
        {c.summary ? <p className="line-clamp-2 text-[13px] text-muted">{c.summary}</p> : null}
        <p className="text-xs text-muted">
          {[c.category, c.minutes ? `${c.minutes} min` : null, c.lessons ? `${c.lessons} lessons` : null]
            .filter(Boolean)
            .join(' · ')}
        </p>
        {c.enrolled && !done ? (
          <Progress value={c.progress} label={`${c.title} progress`} className="mt-1" />
        ) : null}
      </Link>
      {action ? <div className="relative z-[1] mt-3">{action}</div> : null}
    </div>
  );
}

export function LearningView() {
  const toast = useToast();
  const mine = useMyLearning();
  const cat = useCatalogue();
  const enrol = useEnrolAny();
  const [q, setQ] = useState('');
  const [category, setCategory] = useState('all');

  const categories = useMemo(
    () => Array.from(new Set((cat.data ?? []).map((c) => c.category).filter(Boolean) as string[])).sort(),
    [cat.data],
  );
  const filtered = useMemo(
    () =>
      (cat.data ?? []).filter(
        (c) =>
          (category === 'all' || c.category === category) &&
          (!q.trim() || `${c.title} ${c.summary ?? ''}`.toLowerCase().includes(q.trim().toLowerCase())),
      ),
    [cat.data, q, category],
  );

  return (
    <div data-testid="page-learning" className="space-y-5">
      <PageHeader title="Learning" description="Courses, compliance training and certificates." />
      <Async query={mine} rows={3}>
        {(m) => {
          const resume = m.inProgress[0];
          const todo = m.assigned.filter((c) => c.status !== 'completed');
          return (
            <>
              <KpiGrid min={180}>
                <Kpi
                  label="Mandatory complete"
                  value={`${m.mandatoryDone} of ${m.mandatoryTotal}`}
                  sub={`${Math.max(0, m.mandatoryTotal - m.mandatoryDone)} to go`}
                />
                <Kpi
                  label="Hours this year"
                  value={m.hours ?? '-'}
                  sub={m.groupHours != null ? `Group average ${m.groupHours}` : undefined}
                />
                <Kpi label="Certificates" value={m.certificates.length} />
              </KpiGrid>
              {resume ? (
                <Card className="flex flex-wrap items-center justify-between gap-3 bg-navy text-white">
                  <div className="min-w-0">
                    <p className="text-xs font-bold tracking-wider text-sky">CONTINUE WHERE YOU STOPPED</p>
                    <p className="mt-1 break-words text-lg font-extrabold">{resume.title}</p>
                    <p className="text-[13px] text-sky">
                      {Math.round(resume.progress)}% done
                      {resume.dueDate ? ` · due ${formatDate(resume.dueDate)}` : ''}
                    </p>
                  </div>
                  <Link
                    href={`/learning/${resume.id}`}
                    className="inline-flex h-10 items-center rounded-ctl bg-yellow px-4 text-sm font-bold text-navy"
                  >
                    Resume
                  </Link>
                </Card>
              ) : null}
              <section aria-labelledby="assigned-h" data-testid="learning-assigned">
                <Panel title="Assigned to you" description="Set by your company. Mandatory courses first.">
                  <span id="assigned-h" className="sr-only">
                    Assigned to you
                  </span>
                  {todo.length === 0 ? (
                    <EmptyState icon="check" title="Nothing assigned" description="You are all caught up." />
                  ) : (
                    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                      {[...todo]
                        .sort(
                          (a, b) =>
                            Number(b.mandatory) - Number(a.mandatory) ||
                            (a.dueDate ?? '9').localeCompare(b.dueDate ?? '9'),
                        )
                        .map((c) => (
                          <CourseCard key={c.id} c={c} />
                        ))}
                    </div>
                  )}
                </Panel>
              </section>
              {m.certificates.length > 0 ? <Certificates certs={m.certificates} /> : null}
            </>
          );
        }}
      </Async>
      <Panel
        title="Catalogue"
        description="Everything you can take."
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <SearchInput
              value={q}
              onChange={setQ}
              placeholder="Search courses"
              label="Search courses"
              className="min-w-[180px]"
            />
            {categories.length > 0 ? (
              <Select
                aria-label="Filter by category"
                data-testid="filter-category"
                className="h-10 w-40"
                value={category}
                onChange={(e) => setCategory(e.target.value)}
              >
                <option value="all">All topics</option>
                {categories.map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))}
              </Select>
            ) : null}
          </div>
        }
      >
        <Async query={cat}>
          {() =>
            filtered.length === 0 ? (
              <EmptyState icon="book" title="No courses found" description="Try a different search." />
            ) : (
              <div data-testid="list-courses" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                {filtered.map((c) => (
                  <CourseCard
                    key={c.id}
                    c={c}
                    action={
                      !c.enrolled ? (
                        <Button
                          size="sm"
                          variant="outline"
                          loading={enrol.isPending && enrol.variables === c.id}
                          onClick={() =>
                            enrol.mutate(c.id, {
                              onSuccess: () => toast.success('Enrolled', c.title),
                              onError: (e) => toast.error('Could not enrol', errorMessage(e)),
                            })
                          }
                        >
                          Enrol
                        </Button>
                      ) : null
                    }
                  />
                ))}
              </div>
            )
          }
        </Async>
      </Panel>
    </div>
  );
}

function Certificates({ certs }: { certs: Certificate[] }) {
  const toast = useToast();
  const [busy, setBusy] = useState<string | null>(null);
  return (
    <Panel title="My certificates">
      <ul className="divide-y divide-soft">
        {certs.map((c) => (
          <li
            key={c.id}
            data-testid="row-certificates"
            className="flex flex-wrap items-center justify-between gap-3 py-3"
          >
            <div className="min-w-0">
              <p className="text-sm font-bold">{c.title}</p>
              <p className="text-[13px] text-muted">
                {c.issuedAt ? `Issued ${formatDate(c.issuedAt)}` : ''}
                {c.expiresAt ? ` · valid to ${formatDate(c.expiresAt)}` : ''}
              </p>
            </div>
            <Button
              size="sm"
              variant="outline"
              icon="dl"
              loading={busy === c.id}
              onClick={async () => {
                setBusy(c.id);
                try {
                  await downloadCertificate(c.id, c.title);
                } catch (e) {
                  toast.error('Could not download', errorMessage(e));
                } finally {
                  setBusy(null);
                }
              }}
            >
              View certificate
            </Button>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
