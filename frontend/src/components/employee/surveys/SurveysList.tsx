'use client';

import Link from 'next/link';
import { Card, Chip, EmptyState, Icon, PageHeader } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { formatDate } from '@/lib/format';
import { useSurveys } from '@/features/surveys/me-hooks';

export function SurveysList() {
  const q = useSurveys();
  return (
    <div data-testid="page-surveys" className="space-y-5">
      <PageHeader title="Surveys" description="Short check-ins that shape how we work." />
      <Async query={q} rows={3}>
        {(rows) =>
          rows.length === 0 ? (
            <Card>
              <EmptyState
                icon="pulse"
                title="No surveys right now"
                description="When there is something to ask, it shows up here."
              />
            </Card>
          ) : (
            <ul data-testid="list-surveys" className="grid gap-4 md:grid-cols-2">
              {[...rows]
                .sort((a, b) => Number(a.responded) - Number(b.responded))
                .map((s) => (
                  <li key={s.id}>
                    <Link
                      href={`/surveys/${s.id}`}
                      data-testid="survey-card"
                      className="flex h-full flex-col gap-2 rounded-card border border-line bg-white p-5 shadow-card hover:border-royal"
                    >
                      <div className="flex items-start justify-between gap-3">
                        <h2 className="break-words text-base font-extrabold">{s.title}</h2>
                        <span data-testid="status-survey">
                          <Chip kind={s.responded ? 'good' : 'warn'}>{s.responded ? 'Done' : 'To do'}</Chip>
                        </span>
                      </div>
                      {s.description ? <p className="text-sm text-muted">{s.description}</p> : null}
                      <div className="mt-auto flex flex-wrap items-center gap-2 pt-2 text-[13px] text-muted">
                        {s.anonymous ? (
                          <span data-testid="badge-anonymous">
                            <Chip kind="info">
                              <Icon name="lock" size={12} /> Anonymous
                            </Chip>
                          </span>
                        ) : null}
                        {s.questions ? <span>{s.questions} questions</span> : null}
                        {s.closesAt && !s.responded ? <span>Closes {formatDate(s.closesAt)}</span> : null}
                      </div>
                    </Link>
                  </li>
                ))}
            </ul>
          )
        }
      </Async>
    </div>
  );
}
