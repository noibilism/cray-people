'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { Button, Card, Chip, EmptyState, Icon, PageHeader, Panel, Progress, useToast } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { cn } from '@/lib/cn';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import {
  downloadCertificate,
  useCompleteLesson,
  useCourse,
  useEnrol,
  useSubmitQuiz,
} from '@/features/learning/hooks';
import type { CourseDetail, Lesson, QuizResult } from '@/features/learning/schemas';
import { MandatoryBadge } from './LearningView';

const safeUrl = (u: string | null): string | null => (u && /^(https:\/\/|\/)/.test(u) ? u : null);

export function CourseView({ id, initial }: { id: string; initial?: CourseDetail | null }) {
  const q = useCourse(id, initial);
  return (
    <div data-testid="page-learning-detail" className="space-y-5">
      <Link href="/learning" className="inline-flex items-center gap-1 text-sm font-bold text-royal">
        <Icon name="chevronLeft" size={16} /> All learning
      </Link>
      <Async query={q} rows={5}>
        {(c) => <Course c={c} />}
      </Async>
    </div>
  );
}

function Course({ c }: { c: CourseDetail }) {
  const toast = useToast();
  const enrol = useEnrol(c.id);
  const complete = useCompleteLesson();
  const [selected, setSelected] = useState<string | null>(null);
  const [quizOpen, setQuizOpen] = useState(false);
  const [result, setResult] = useState<QuizResult | null>(null);
  const [dl, setDl] = useState(false);

  useEffect(() => {
    if (selected || c.lessons.length === 0) return;
    setSelected((c.lessons.find((l) => !l.complete) ?? c.lessons[0])?.id ?? null);
  }, [c.lessons, selected]);

  const ensureEnrolled = async () => {
    if (c.enrolled) return;
    await enrol.mutateAsync();
  };

  const lesson = c.lessons.find((l) => l.id === selected) ?? null;
  const certId = result?.certificateId ?? c.certificateId;
  const done = c.progress >= 100;

  return (
    <>
      <PageHeader
        title={c.title}
        description={c.summary ?? undefined}
        actions={
          !c.enrolled ? (
            <Button
              data-testid="btn-enrol"
              loading={enrol.isPending}
              onClick={() =>
                enrol.mutate(undefined, {
                  onSuccess: () => toast.success('You are enrolled', c.title),
                  onError: (e) => toast.error('Could not enrol', errorMessage(e)),
                })
              }
            >
              Enrol
            </Button>
          ) : undefined
        }
      />
      <div className="flex flex-wrap items-center gap-2">
        {c.mandatory ? (
          <MandatoryBadge due={done ? null : c.dueDate} />
        ) : (
          <Chip kind="neutral">Optional</Chip>
        )}
        {c.category ? <Chip kind="info">{c.category}</Chip> : null}
        {c.minutes ? <span className="text-[13px] text-muted">{c.minutes} min</span> : null}
        {c.dueDate && !c.mandatory ? (
          <span className="text-[13px] text-muted">Due {formatDate(c.dueDate)}</span>
        ) : null}
      </div>
      <Card>
        <div className="flex items-center gap-3">
          <Progress value={c.progress} label="Course progress" className="flex-1" />
          <span data-testid="course-progress" className="flex-none text-sm font-extrabold tabular-nums">
            {Math.round(c.progress)}% complete
          </span>
        </div>
      </Card>
      <div className="grid gap-5 lg:grid-cols-[1fr_340px]">
        <div className="min-w-0 space-y-5">
          <Panel title={lesson ? lesson.title : 'Lessons'}>
            {lesson ? (
              <Player
                lesson={lesson}
                busy={complete.isPending}
                onComplete={async () => {
                  try {
                    await ensureEnrolled();
                    await complete.mutateAsync(lesson.id);
                    toast.success('Lesson complete');
                  } catch (e) {
                    toast.error('Could not save progress', errorMessage(e));
                  }
                }}
              />
            ) : (
              <EmptyState
                icon="book"
                title="No lessons yet"
                description="The author has not added lessons to this course."
              />
            )}
          </Panel>
          {quizOpen && c.quiz ? (
            <QuizPanel
              quiz={c.quiz}
              ensureEnrolled={ensureEnrolled}
              result={result}
              onResult={setResult}
              onReset={() => setResult(null)}
            />
          ) : null}
        </div>
        <div className="min-w-0 space-y-5">
          <Panel title="Lessons">
            {c.lessons.length === 0 ? (
              <p className="text-sm text-muted">Nothing here yet.</p>
            ) : (
              <ol className="space-y-1.5">
                {c.lessons.map((l, i) => (
                  <li key={l.id}>
                    <button
                      type="button"
                      data-testid="lesson"
                      data-complete={String(l.complete)}
                      aria-current={l.id === selected ? 'true' : undefined}
                      onClick={() => setSelected(l.id)}
                      className={cn(
                        'flex min-h-11 w-full items-center gap-3 rounded-ctl border px-3 py-2 text-left text-sm',
                        l.id === selected ? 'border-royal bg-tint' : 'border-line bg-white hover:bg-page',
                      )}
                    >
                      <span
                        className={cn(
                          'flex h-6 w-6 flex-none items-center justify-center rounded-full text-xs font-extrabold',
                          l.complete ? 'bg-good-bg text-good' : 'bg-soft text-muted',
                        )}
                      >
                        {l.complete ? <Icon name="check" size={14} strokeWidth={3} /> : i + 1}
                      </span>
                      <span className="min-w-0 flex-1 break-words font-semibold">{l.title}</span>
                      <span className="flex-none text-xs text-muted">
                        <Icon
                          name={l.type === 'video' ? 'video' : 'doc'}
                          size={14}
                          className="mr-1 inline"
                          aria-hidden="true"
                        />
                        {l.minutes ? `${l.minutes} min` : l.type}
                        <span className="sr-only">{l.complete ? ', completed' : ''}</span>
                      </span>
                    </button>
                  </li>
                ))}
              </ol>
            )}
          </Panel>
          {c.quiz ? (
            <Panel title="Quiz" description={`Pass mark ${c.quiz.passMark}%`}>
              <Button
                className="w-full"
                data-testid="btn-start-quiz"
                onClick={async () => {
                  try {
                    await ensureEnrolled();
                    setResult(null);
                    setQuizOpen(true);
                  } catch (e) {
                    toast.error('Could not start the quiz', errorMessage(e));
                  }
                }}
              >
                {quizOpen ? 'Restart quiz' : 'Start quiz'}
              </Button>
            </Panel>
          ) : null}
          {certId ? (
            <Panel title="Certificate">
              <Button
                className="w-full"
                icon="dl"
                data-testid="btn-download-certificate"
                loading={dl}
                onClick={async () => {
                  setDl(true);
                  try {
                    await downloadCertificate(certId, c.title);
                  } catch (e) {
                    toast.error('Could not download', errorMessage(e));
                  } finally {
                    setDl(false);
                  }
                }}
              >
                Download certificate
              </Button>
            </Panel>
          ) : null}
        </div>
      </div>
    </>
  );
}

function Player({ lesson, busy, onComplete }: { lesson: Lesson; busy: boolean; onComplete: () => void }) {
  const url = safeUrl(lesson.url);
  return (
    <div className="space-y-4">
      {lesson.type === 'video' && url ? (
        <video
          controls
          preload="metadata"
          src={url}
          className="aspect-video w-full rounded-xl bg-navy"
          aria-label={lesson.title}
        >
          Your browser cannot play this video.
        </video>
      ) : lesson.body ? (
        <div className="whitespace-pre-wrap break-words rounded-xl bg-page p-4 text-sm leading-relaxed">
          {lesson.body}
        </div>
      ) : url ? (
        <a
          href={url}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex items-center gap-2 text-sm font-bold text-royal underline"
        >
          <Icon name="external" size={16} /> Open the document in a new tab
        </a>
      ) : (
        <p className="rounded-xl bg-page p-4 text-sm text-muted">
          Read the material your trainer shared, then mark this lesson complete.
        </p>
      )}
      <div className="flex justify-end">
        <Button
          data-testid="btn-complete-lesson"
          loading={busy}
          variant={lesson.complete ? 'outline' : 'primary'}
          onClick={onComplete}
        >
          {lesson.complete ? 'Completed' : 'Mark as complete'}
        </Button>
      </div>
    </div>
  );
}

function QuizPanel({
  quiz,
  ensureEnrolled,
  result,
  onResult,
  onReset,
}: {
  quiz: NonNullable<CourseDetail['quiz']>;
  ensureEnrolled: () => Promise<void>;
  result: QuizResult | null;
  onResult: (r: QuizResult) => void;
  onReset: () => void;
}) {
  const toast = useToast();
  const submit = useSubmitQuiz();
  const [picked, setPicked] = useState<Record<string, string[]>>({});
  const toggle = (qid: string, oid: string, multiple: boolean) =>
    setPicked((p) => {
      const cur = p[qid] ?? [];
      if (!multiple) return { ...p, [qid]: [oid] };
      return { ...p, [qid]: cur.includes(oid) ? cur.filter((x) => x !== oid) : [...cur, oid] };
    });
  return (
    <Panel title={quiz.title} description={`Pass mark ${quiz.passMark}%`}>
      {result ? (
        <div
          data-testid="quiz-result"
          data-passed={String(result.passed)}
          role="status"
          className={cn('mb-4 rounded-xl p-4', result.passed ? 'bg-good-bg text-good' : 'bg-bad-bg text-bad')}
        >
          <p className="text-base font-extrabold">{result.passed ? 'You passed' : 'Not passed yet'}</p>
          <p className="text-sm">
            {result.score !== null ? `You scored ${Math.round(result.score)}%. ` : ''}
            {result.passed
              ? 'Your certificate is ready.'
              : `You need ${result.passMark ?? quiz.passMark}% to pass.`}
          </p>
          {!result.passed ? (
            <Button
              size="sm"
              variant="outline"
              className="mt-3"
              onClick={() => {
                setPicked({});
                onReset();
              }}
            >
              Try again
            </Button>
          ) : null}
        </div>
      ) : null}
      {!result || !result.passed ? (
        <form
          noValidate
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await ensureEnrolled();
              const r = await submit.mutateAsync({
                quizId: quiz.id,
                answers: quiz.questions.map((q) => ({ question_id: q.id, option_ids: picked[q.id] ?? [] })),
              });
              onResult(r);
            } catch (err) {
              toast.error('Could not submit the quiz', errorMessage(err));
            }
          }}
          className="space-y-5"
        >
          {quiz.questions.map((q, i) => (
            <fieldset key={q.id} data-testid="quiz-question" className="space-y-2">
              <legend className="text-sm font-extrabold">
                {i + 1}. {q.prompt}
              </legend>
              {q.multiple ? <p className="text-xs text-muted">Choose all that apply.</p> : null}
              {q.options.map((o) => (
                <label
                  key={o.id}
                  className="flex min-h-11 cursor-pointer items-center gap-3 rounded-ctl border border-[#D5E2F5] px-3 text-sm font-semibold hover:bg-tint"
                >
                  <input
                    type={q.multiple ? 'checkbox' : 'radio'}
                    name={`quiz-${q.id}`}
                    data-testid="quiz-option"
                    checked={(picked[q.id] ?? []).includes(o.id)}
                    onChange={() => toggle(q.id, o.id, q.multiple)}
                    className="h-4 w-4 accent-royal"
                  />
                  {o.label}
                </label>
              ))}
            </fieldset>
          ))}
          <div className="flex justify-end">
            <Button type="submit" data-testid="btn-submit-quiz" loading={submit.isPending}>
              Submit quiz
            </Button>
          </div>
        </form>
      ) : null}
    </Panel>
  );
}
