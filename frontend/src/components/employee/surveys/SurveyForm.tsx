'use client';

import Link from 'next/link';
import { useMemo, useState } from 'react';
import { Button, Card, Icon, PageHeader, Progress, Textarea } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { cn } from '@/lib/cn';
import { errorMessage, isApiError } from '@/lib/errors';
import { useRespond, useSurvey } from '@/features/surveys/me-hooks';
import type { AnswerValue, SurveyDetail, SurveyQuestion } from '@/features/surveys/me-schemas';

export function SurveyForm({ id, initial }: { id: string; initial?: SurveyDetail | null }) {
  const q = useSurvey(id, initial);
  return (
    <div data-testid="page-surveys-detail" className="space-y-5">
      <Async query={q} rows={5}>
        {(s) => <Body survey={s} />}
      </Async>
    </div>
  );
}

function Body({ survey }: { survey: SurveyDetail }) {
  const respond = useRespond(survey.id);
  const [answers, setAnswers] = useState<Record<string, AnswerValue>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [done, setDone] = useState(false);
  const answered = useMemo(
    () => survey.questions.filter((q) => answers[q.id] !== undefined && answers[q.id] !== '').length,
    [answers, survey.questions],
  );

  if (done || survey.responded) {
    return (
      <>
        <PageHeader title={survey.title} />
        <Card data-testid="survey-thanks">
          <div className="flex flex-col items-center py-8 text-center">
            <span className="mb-3 flex h-12 w-12 items-center justify-center rounded-full bg-good-bg text-good">
              <Icon name="check" size={22} />
            </span>
            <h2 className="text-lg font-extrabold">
              {done ? 'Thank you' : 'You have already answered this survey'}
            </h2>
            <p className="mt-1 max-w-sm text-sm text-muted">
              {survey.anonymous
                ? `Your answers are anonymous. Results show only for groups of ${survey.minCohort} or more people.`
                : 'Your answers were saved.'}
            </p>
            <Link href="/surveys" className="mt-4 text-sm font-bold text-royal underline">
              Back to surveys
            </Link>
          </div>
        </Card>
      </>
    );
  }

  const set = (qid: string, v: AnswerValue) => {
    setAnswers((a) => ({ ...a, [qid]: v }));
    setErrors((e) => Object.fromEntries(Object.entries(e).filter(([k]) => k !== qid)));
  };

  const submit = () => {
    setFormError(null);
    const out: Record<string, string> = {};
    for (const q of survey.questions) {
      const v = answers[q.id];
      if (q.required && (v === undefined || v === '')) out[q.id] = 'Please answer this one.';
    }
    if (Object.keys(out).length) {
      setErrors(out);
      setFormError(
        `Answer the ${Object.keys(out).length} highlighted question${Object.keys(out).length === 1 ? '' : 's'} to continue.`,
      );
      return;
    }
    setErrors({});
    const payload = survey.questions
      .filter((q) => answers[q.id] !== undefined && answers[q.id] !== '')
      .map((q) => ({ question_id: q.id, value: answers[q.id] as AnswerValue }));
    respond.mutate(payload, {
      onSuccess: () => setDone(true),
      onError: (e) => setFormError(isApiError(e) ? e.display : errorMessage(e)),
    });
  };

  return (
    <>
      <PageHeader
        title={survey.title}
        description={
          survey.description ??
          `${survey.questions.length} questions${survey.anonymous ? ', your answers are anonymous' : ''}`
        }
        actions={
          <Link href="/surveys" className="text-sm font-bold text-royal underline">
            Skip for now
          </Link>
        }
      />
      {survey.anonymous ? (
        <div
          data-testid="anonymous-notice"
          className="flex items-start gap-3 rounded-card border border-sky bg-tint p-4 text-royal"
        >
          <Icon name="lock" className="mt-0.5 flex-none" />
          <p className="text-sm font-semibold">
            Anonymous. Nobody can see who said what. Results show only for groups of {survey.minCohort} or
            more people.
          </p>
        </div>
      ) : null}
      <div className="flex items-center gap-3">
        <Progress value={answered} max={Math.max(1, survey.questions.length)} label="Questions answered" />
        <span className="flex-none text-[13px] font-bold text-muted">
          {answered} of {survey.questions.length}
        </span>
      </div>
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
        className="space-y-4"
      >
        {survey.questions.map((q, i) => (
          <Question
            key={q.id}
            q={q}
            index={i}
            value={answers[q.id]}
            error={errors[q.id]}
            onChange={(v) => set(q.id, v)}
          />
        ))}
        {formError ? (
          <p
            data-testid="form-error"
            role="alert"
            className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad"
          >
            {formError}
          </p>
        ) : null}
        <div className="flex justify-end">
          <Button type="submit" size="lg" data-testid="btn-submit-survey" loading={respond.isPending}>
            Submit answers
          </Button>
        </div>
      </form>
    </>
  );
}

function Question({
  q,
  index,
  value,
  error,
  onChange,
}: {
  q: SurveyQuestion;
  index: number;
  value: AnswerValue | undefined;
  error?: string;
  onChange: (v: AnswerValue) => void;
}) {
  const labelId = `q-${q.id}`;
  return (
    <fieldset
      data-testid="survey-question"
      className={cn('rounded-card border bg-white p-5 shadow-card', error ? 'border-bad-dot' : 'border-line')}
    >
      <legend className="sr-only">Question {index + 1}</legend>
      <p className="text-xs font-extrabold tracking-wider text-muted">QUESTION {index + 1}</p>
      <p id={labelId} className="mt-1 text-[17px] font-bold">
        {q.prompt}
        {!q.required ? <span className="ml-2 text-xs font-semibold text-muted">(optional)</span> : null}
      </p>
      {q.type === 'scale' ? (
        <div className="mt-4">
          <div
            data-testid="survey-scale"
            role="radiogroup"
            aria-labelledby={labelId}
            className="flex flex-wrap gap-2"
          >
            {Array.from({ length: q.max - q.min + 1 }, (_, k) => q.min + k).map((n) => {
              const on = value === n;
              return (
                <button
                  key={n}
                  type="button"
                  role="radio"
                  aria-checked={on}
                  data-testid="survey-scale-option"
                  onClick={() => onChange(n)}
                  className={cn(
                    'flex h-11 min-w-11 items-center justify-center rounded-ctl border px-3 text-sm font-extrabold',
                    on ? 'border-navy bg-navy text-white' : 'border-[#D5E2F5] bg-white hover:bg-tint',
                  )}
                >
                  {n}
                </button>
              );
            })}
          </div>
          <div className="mt-2 flex justify-between text-xs text-muted">
            <span>{q.minLabel ?? (q.max === 5 ? 'Disagree' : 'Not likely')}</span>
            <span>{q.maxLabel ?? (q.max === 5 ? 'Agree' : 'Very likely')}</span>
          </div>
        </div>
      ) : q.type === 'choice' ? (
        <div className="mt-3 space-y-2" role="radiogroup" aria-labelledby={labelId}>
          {q.options.map((o) => (
            <label
              key={o.value}
              className="flex min-h-11 cursor-pointer items-center gap-3 rounded-ctl border border-[#D5E2F5] px-3 text-sm font-semibold hover:bg-tint"
            >
              <input
                type="radio"
                name={q.id}
                data-testid="survey-choice"
                checked={value === o.value}
                onChange={() => onChange(o.value)}
                className="h-4 w-4 accent-royal"
              />
              {o.label}
            </label>
          ))}
        </div>
      ) : (
        <div className="mt-3">
          <Textarea
            data-testid="field-answer"
            aria-labelledby={labelId}
            rows={3}
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            placeholder="Anything to add? (optional)"
          />
        </div>
      )}
      {error ? (
        <p role="alert" className="mt-2 text-xs font-semibold text-bad">
          {error}
        </p>
      ) : null}
      {q.type === 'scale' && value !== undefined ? <span className="sr-only">Selected {value}</span> : null}
    </fieldset>
  );
}
