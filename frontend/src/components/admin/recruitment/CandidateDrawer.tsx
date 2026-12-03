'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Input, Select, Textarea } from '@/components/ui/Form';
import { Drawer } from '@/components/ui/Modal';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { ErrorState } from '@/components/ui/EmptyState';
import { errorMessage } from '@/lib/errors';
import { formatDate, formatDateTime, formatMoney } from '@/lib/format';
import {
  useAddNote,
  useAddScorecard,
  useApplication,
  useMoveStage,
  useScheduleInterview,
  useSendOffer,
} from '@/features/admin-recruitment/hooks';
import {
  CRITERIA,
  RECOMMENDATIONS,
  STAGES,
  candidateName,
  stageKey,
  stageKind,
  stageLabel,
  type ApplicationDetail,
} from '@/features/admin-recruitment/schemas';
import { splitApiError, titleCase, toMinor } from '@/features/workflow/util';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { FormField } from '@/components/admin/workflow/dialogs';
import { StatusChip } from '@/components/admin/workflow/StatusChip';

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="border-t border-line pt-4">
      <h3 className="mb-3 text-sm font-extrabold">{title}</h3>
      {children}
    </section>
  );
}

function Notes({ a }: { a: ApplicationDetail }) {
  const add = useAddNote(a.id);
  const [note, setNote] = useState('');
  const [err, setErr] = useState<string | null>(null);
  const submit = async () => {
    if (!note.trim()) {
      setErr('Write a note first');
      return;
    }
    setErr(null);
    try {
      await add.mutateAsync({ body: note.trim() });
      setNote('');
    } catch (e) {
      setErr(splitApiError(e).form ?? 'Could not add the note');
    }
  };
  return (
    <Section title="Notes">
      <ul className="mb-3 space-y-2" data-testid="list-notes">
        {(a.notes ?? []).map((n, i) => (
          <li key={n.id ?? i} data-testid="row-notes" className="rounded-xl bg-page px-3 py-2 text-sm">
            <p>{n.body}</p>
            <p className="mt-1 text-xs text-muted">
              {[n.author_name, n.created_at ? formatDateTime(n.created_at) : null]
                .filter(Boolean)
                .join(' · ')}
            </p>
          </li>
        ))}
        {(a.notes ?? []).length === 0 ? <li className="text-[13px] text-muted">No notes yet.</li> : null}
      </ul>
      <FormField name="note" label="Add a note" error={err}>
        <Textarea data-testid="field-note" rows={2} value={note} onChange={(e) => setNote(e.target.value)} />
      </FormField>
      <Button size="sm" className="mt-2" data-testid="btn-add-note" loading={add.isPending} onClick={submit}>
        Add note
      </Button>
    </Section>
  );
}

function Scorecards({ a }: { a: ApplicationDetail }) {
  const add = useAddScorecard(a.id);
  const [rec, setRec] = useState('yes');
  const [scores, setScores] = useState<Record<string, string>>({});
  const [comment, setComment] = useState('');
  const [err, setErr] = useState<string | null>(null);
  const submit = async () => {
    const ratings = CRITERIA.map((c) => ({ criterion: c, score: Number(scores[c] ?? '') }));
    if (ratings.some((r) => !(r.score >= 1 && r.score <= 5))) {
      setErr('Rate every criterion from 1 to 5');
      return;
    }
    setErr(null);
    try {
      await add.mutateAsync({ recommendation: rec, ratings, comment: comment.trim() || undefined });
      setScores({});
      setComment('');
    } catch (e) {
      setErr(splitApiError(e).form ?? 'Could not save the scorecard');
    }
  };
  return (
    <Section title="Scorecards">
      <ul className="mb-3 space-y-2" data-testid="list-scorecards">
        {(a.scorecards ?? []).map((s, i) => (
          <li key={s.id ?? i} className="rounded-xl bg-page px-3 py-2 text-sm">
            <p className="font-bold">
              {s.author_name ?? 'Interviewer'} <Chip kind="info">{titleCase(s.recommendation ?? '')}</Chip>
            </p>
            <p className="text-xs text-muted">
              {(s.ratings ?? []).map((r) => `${r.criterion} ${r.score}/5`).join(' · ')}
            </p>
            {s.comment ? <p className="mt-1">{s.comment}</p> : null}
          </li>
        ))}
        {(a.scorecards ?? []).length === 0 ? (
          <li className="text-[13px] text-muted">No scorecards yet.</li>
        ) : null}
      </ul>
      <div className="grid gap-3 sm:grid-cols-3">
        {CRITERIA.map((c) => (
          <FormField key={c} name={`score-${c}`} label={c}>
            <Select
              aria-label={`${c} rating`}
              data-testid={`field-score_${c.split(' ')[0]?.toLowerCase()}`}
              value={scores[c] ?? ''}
              onChange={(e) => setScores((p) => ({ ...p, [c]: e.target.value }))}
            >
              <option value="">Rate</option>
              {[1, 2, 3, 4, 5].map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </Select>
          </FormField>
        ))}
      </div>
      <FormField name="recommendation" label="Recommendation" className="mt-3">
        <Select data-testid="field-recommendation" value={rec} onChange={(e) => setRec(e.target.value)}>
          {RECOMMENDATIONS.map((r) => (
            <option key={r.value} value={r.value}>
              {r.label}
            </option>
          ))}
        </Select>
      </FormField>
      <FormField name="scorecard_comment" label="Comment" className="mt-3">
        <Textarea
          data-testid="field-scorecard_comment"
          rows={2}
          value={comment}
          onChange={(e) => setComment(e.target.value)}
        />
      </FormField>
      {err ? (
        <p role="alert" className="mt-2 text-[13px] font-semibold text-bad">
          {err}
        </p>
      ) : null}
      <Button
        size="sm"
        className="mt-2"
        data-testid="btn-add-scorecard"
        loading={add.isPending}
        onClick={submit}
      >
        Save scorecard
      </Button>
    </Section>
  );
}

function Interviews({ a }: { a: ApplicationDetail }) {
  const add = useScheduleInterview(a.id);
  const [f, setF] = useState({ starts_at: '', type: 'panel', panel: '', location: '' });
  const [err, setErr] = useState<string | null>(null);
  const submit = async () => {
    if (!f.starts_at) {
      setErr('Choose a date and time');
      return;
    }
    setErr(null);
    try {
      await add.mutateAsync({ ...f, starts_at: new Date(f.starts_at).toISOString() });
      setF({ starts_at: '', type: 'panel', panel: '', location: '' });
    } catch (e) {
      setErr(splitApiError(e).form ?? 'Could not schedule');
    }
  };
  return (
    <Section title="Interviews">
      <ul className="mb-3 space-y-2" data-testid="list-interviews">
        {(a.interviews ?? []).map((i, n) => (
          <li key={i.id ?? n} className="rounded-xl bg-page px-3 py-2 text-sm">
            <p className="font-bold">{formatDateTime(i.starts_at)}</p>
            <p className="text-xs text-muted">
              {[titleCase(i.type ?? ''), i.panel, i.location].filter(Boolean).join(' · ')}
            </p>
          </li>
        ))}
        {(a.interviews ?? []).length === 0 ? (
          <li className="text-[13px] text-muted">Nothing scheduled.</li>
        ) : null}
      </ul>
      <div className="grid gap-3 sm:grid-cols-2">
        <FormField name="starts_at" label="Date and time" error={err}>
          <Input
            data-testid="field-starts_at"
            type="datetime-local"
            value={f.starts_at}
            onChange={(e) => setF({ ...f, starts_at: e.target.value })}
          />
        </FormField>
        <FormField name="interview_type" label="Type">
          <Select
            data-testid="field-interview_type"
            value={f.type}
            onChange={(e) => setF({ ...f, type: e.target.value })}
          >
            <option value="phone">Phone screen</option>
            <option value="panel">Panel</option>
            <option value="technical">Technical</option>
            <option value="final">Final</option>
          </Select>
        </FormField>
        <FormField name="panel" label="Panel">
          <Input
            data-testid="field-panel"
            value={f.panel}
            onChange={(e) => setF({ ...f, panel: e.target.value })}
          />
        </FormField>
        <FormField name="interview_location" label="Where">
          <Input
            data-testid="field-interview_location"
            value={f.location}
            onChange={(e) => setF({ ...f, location: e.target.value })}
          />
        </FormField>
      </div>
      <Button
        size="sm"
        className="mt-2"
        variant="outline"
        data-testid="btn-schedule-interview"
        loading={add.isPending}
        onClick={submit}
      >
        Schedule interview
      </Button>
    </Section>
  );
}

function Offer({ a }: { a: ApplicationDetail }) {
  const add = useSendOffer(a.id);
  const cur = useDefaultCurrency(a.offer?.currency);
  const [f, setF] = useState({ salary: '', currency: cur, start: '', expires: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const submit = async () => {
    const errs: Record<string, string> = {};
    const minor = toMinor(f.salary, f.currency);
    if (minor === null || minor === 0) errs.offer_salary = 'Enter the annual salary';
    if (!f.start) errs.offer_start = 'Choose a start date';
    setErrors(errs);
    if (Object.keys(errs).length || minor === null) return;
    try {
      await add.mutateAsync({
        salary_minor: minor,
        currency: f.currency,
        start_date: f.start,
        expires_at: f.expires || undefined,
      });
    } catch (e) {
      setErrors({
        ...splitApiError(e).fields,
        ...(splitApiError(e).form ? { offer_salary: splitApiError(e).form as string } : {}),
      });
    }
  };
  return (
    <Section title="Offer">
      {a.offer ? (
        <p className="mb-3 rounded-xl bg-page px-3 py-2 text-sm" data-testid="offer-summary">
          <strong>{formatMoney(a.offer.salary_minor, a.offer.currency ?? cur)}</strong> a year, starts{' '}
          {formatDate(a.offer.start_date)}
          {a.offer.expires_at ? `, expires ${formatDate(a.offer.expires_at)}` : ''}.{' '}
          <Chip kind="info">{titleCase(a.offer.status ?? 'sent')}</Chip>
        </p>
      ) : (
        <p className="mb-3 text-[13px] text-muted">No offer yet.</p>
      )}
      <div className="grid gap-3 sm:grid-cols-2">
        <FormField
          name="offer_salary"
          label={`Annual salary (${f.currency})`}
          error={errors.offer_salary ?? errors.salary_minor}
        >
          <Input
            data-testid="field-offer_salary"
            inputMode="decimal"
            value={f.salary}
            onChange={(e) => setF({ ...f, salary: e.target.value })}
          />
        </FormField>
        <FormField name="offer_start" label="Start date" error={errors.offer_start ?? errors.start_date}>
          <Input
            data-testid="field-offer_start"
            type="date"
            value={f.start}
            onChange={(e) => setF({ ...f, start: e.target.value })}
          />
        </FormField>
        <FormField name="offer_expires" label="Offer expires">
          <Input
            data-testid="field-offer_expires"
            type="date"
            value={f.expires}
            onChange={(e) => setF({ ...f, expires: e.target.value })}
          />
        </FormField>
      </div>
      <Button
        size="sm"
        className="mt-2"
        variant="outline"
        data-testid="btn-send-offer"
        loading={add.isPending}
        onClick={submit}
      >
        {a.offer ? 'Update offer' : 'Record offer'}
      </Button>
    </Section>
  );
}

export function CandidateDrawer({
  id,
  onClose,
  onHire,
}: {
  id: string | null;
  onClose: () => void;
  onHire: (a: ApplicationDetail) => void;
}) {
  const q = useApplication(id);
  const move = useMoveStage();
  const a = q.data;
  const key = a ? stageKey(a.stage) : '';
  const name = a ? candidateName(a) : 'Candidate';
  const options = STAGES.filter((s) => s.key !== 'hired' || key === 'hired').map((s) => s.key as string);
  if (key === 'rejected' || !options.includes('rejected')) options.push('rejected');
  return (
    <Drawer open={id !== null} onClose={onClose} title={name} description={a?.vacancy_title ?? undefined}>
      {q.isLoading ? (
        <SkeletonRows rows={6} />
      ) : q.isError || !a ? (
        <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
      ) : (
        <div data-testid="candidate-drawer" className="space-y-5">
          <div className="space-y-1 text-sm">
            {a.email ? (
              <p>
                <a className="font-semibold text-royal hover:underline" href={`mailto:${a.email}`}>
                  {a.email}
                </a>
              </p>
            ) : null}
            {a.phone ? <p className="text-muted">{a.phone}</p> : null}
            {a.location ? <p className="text-muted">{a.location}</p> : null}
            {a.cv_url ? (
              <p>
                <a
                  className="font-semibold text-royal hover:underline"
                  href={a.cv_url}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  Open CV
                </a>
              </p>
            ) : null}
          </div>
          <div className="flex flex-wrap items-end gap-3">
            <FormField name="stage" label="Stage" className="min-w-[160px] flex-1">
              <Select
                data-testid="field-stage"
                value={key}
                disabled={key === 'hired'}
                onChange={(e) => move.mutate({ id: a.id, stage: e.target.value })}
              >
                {options.map((o) => (
                  <option key={o} value={o}>
                    {stageLabel(o)}
                  </option>
                ))}
              </Select>
            </FormField>
            <StatusChip thing="stage" kind={stageKind(a.stage)} label={stageLabel(a.stage)} />
            {key === 'offer' ? (
              <Button variant="accent" data-testid="btn-hire" onClick={() => onHire(a)}>
                Hire
              </Button>
            ) : null}
          </div>
          <Notes a={a} />
          <Scorecards a={a} />
          <Interviews a={a} />
          <Offer a={a} />
        </div>
      )}
    </Drawer>
  );
}
