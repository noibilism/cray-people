'use client';

import { useState } from 'react';
import { Button, Chip, EmptyState, Panel, Skeleton, Textarea, useToast } from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useCheckins, useConfirmCheckin, type CheckinScope } from '@/features/career/hooks';
import {
  CHECKIN_NOTE_MAX,
  checkinNoteForm,
  checkinStatusView,
  periodLabel,
  type Checkin,
  type CheckinViewer,
} from '@/features/career/schemas';
import { CheckinDialog } from './CheckinDialog.lazy';

const SIDES = ['employee', 'manager', 'hr'] as const;
const SIDE_LABEL = { employee: 'Employee', manager: 'Manager', hr: 'HR' } as const;

const dates = (c: Checkin) =>
  c.periodStart && c.periodEnd ? `${formatDate(c.periodStart)} to ${formatDate(c.periodEnd)}` : '';

function Sides({ c, viewer }: { c: Checkin; viewer: CheckinViewer }) {
  return (
    <ul data-testid="checkin-sides" className="grid gap-2 sm:grid-cols-3">
      {SIDES.map((k) => {
        const s = c[k];
        const who = viewer === k ? 'You' : SIDE_LABEL[k];
        return (
          <li key={k} data-testid={`checkin-side-${k}`} data-confirmed={s.confirmed} className="rounded-ctl border border-line px-3 py-2">
            <p className="text-[11px] font-bold uppercase tracking-wider text-muted">{who}</p>
            <p className="mt-0.5 text-sm font-bold">
              {s.confirmed ? 'Confirmed' : 'Not confirmed yet'}
            </p>
            {s.confirmed ? (
              <p className="text-xs text-muted">
                {[s.byName, s.confirmedAt ? formatDate(s.confirmedAt) : ''].filter(Boolean).join(' on ')}
              </p>
            ) : null}
            {s.note ? <p className="mt-1 break-words text-[13px]">{s.note}</p> : null}
          </li>
        );
      })}
    </ul>
  );
}

const WHO: Record<CheckinViewer, string> = {
  employee: 'Review your plan goals with your manager, then confirm. Add a note if you like.',
  manager: 'Review the plan goals with the employee, then confirm. Confirming changes no pay or title.',
  hr: 'Confirm to record that the discussion happened. It changes nothing else.',
};

function Current({ c, viewer, scope }: { c: Checkin; viewer: CheckinViewer; scope: CheckinScope }) {
  const toast = useToast();
  const confirm = useConfirmCheckin(scope);
  const [note, setNote] = useState('');
  const [error, setError] = useState('');
  const [asking, setAsking] = useState(false);
  const st = checkinStatusView(c.status, viewer);
  const mine = c[viewer];
  const canConfirm = !mine.confirmed && c.status !== 'confirmed';

  function ask() {
    const p = checkinNoteForm.safeParse({ note });
    if (!p.success) return setError(p.error.issues[0]?.message ?? 'Check the note');
    setError('');
    setAsking(true);
  }
  function go() {
    confirm.mutate(
      { period: c.period, note: note.trim() },
      {
        onSuccess: () => {
          toast.success('Quarter confirmed', periodLabel(c.period));
          setNote('');
          setAsking(false);
        },
        onError: (e) => {
          setAsking(false);
          setError(errorMessage(e));
        },
      },
    );
  }
  const action = (
    <>
      <label htmlFor={`checkin-note-${viewer}`} className="text-[13px] font-bold">
        Note (optional)
      </label>
      <Textarea
        id={`checkin-note-${viewer}`}
        data-testid="field-checkin-note"
        rows={3}
        maxLength={CHECKIN_NOTE_MAX}
        value={note}
        onChange={(e) => setNote(e.target.value)}
        aria-invalid={error ? true : undefined}
        placeholder="Anything worth recording from the conversation"
      />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span data-testid="checkin-note-count" className="text-xs tabular-nums text-muted">
          {note.length} of {CHECKIN_NOTE_MAX}
        </span>
        <Button data-testid="btn-confirm-quarter" loading={confirm.isPending} onClick={ask}>
          {viewer === 'hr' ? 'HR confirm' : 'Confirm this quarter'}
        </Button>
      </div>
      {error ? (
        <p role="alert" data-testid="error-checkin" className="text-xs font-semibold text-bad">
          {error}
        </p>
      ) : null}
    </>
  );
  return (
    <div data-testid="checkin-current" data-period={c.period} className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <p data-testid="checkin-period" className="text-[15px] font-extrabold">
            {periodLabel(c.period)}
          </p>
          {dates(c) ? (
            <p data-testid="checkin-dates" className="text-[13px] text-muted">
              {dates(c)}
            </p>
          ) : null}
        </div>
        <Chip kind={st.kind} data-testid="checkin-status">
          {st.label}
        </Chip>
      </div>
      <Sides c={c} viewer={viewer} />
      {canConfirm ? (
        <div className="space-y-2" data-testid="checkin-action">
          <p className="text-[13px] text-muted">{WHO[viewer]}</p>
          {viewer === 'hr' ? <Can permission="career:manage">{action}</Can> : action}
        </div>
      ) : (
        <p data-testid="checkin-final" className="text-[13px] text-muted">
          {c.status === 'confirmed' ? 'This quarter is confirmed and final.' : 'You confirmed this quarter. It is final.'}
        </p>
      )}
      <CheckinDialog
        open={asking}
        viewer={viewer}
        periodLabel={periodLabel(c.period)}
        loading={confirm.isPending}
        onConfirm={go}
        onClose={() => setAsking(false)}
      />
    </div>
  );
}

function History({ rows, viewer }: { rows: Checkin[]; viewer: CheckinViewer }) {
  if (rows.length === 0) return null;
  return (
    <div className="mt-5 border-t border-line pt-4">
      <p className="text-[13px] font-bold text-muted">Past quarters</p>
      <ul data-testid="list-checkin-history" className="mt-1 divide-y divide-soft">
        {rows.map((c) => {
          const st = checkinStatusView(c.status, viewer);
          const notes = SIDES.filter((k) => c[k].note);
          return (
            <li key={c.period} data-testid="row-checkin-history" className="flex flex-wrap items-center justify-between gap-2 py-2.5">
              <div className="min-w-0">
                <p className="text-sm font-bold">{periodLabel(c.period)}</p>
                {dates(c) ? <p className="text-xs text-muted">{dates(c)}</p> : null}
                {notes.map((k) => (
                  <p key={k} className="mt-0.5 break-words text-xs text-muted">
                    {SIDE_LABEL[k]} note: {c[k].note}
                  </p>
                ))}
              </div>
              <Chip kind={st.kind} data-testid="history-status">
                {st.label}
              </Chip>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/** Quarterly check-in: this quarter, what each side confirmed, a note and one confirm button, then past quarters. */
export function CheckinPanel({ viewer, scope }: { viewer: CheckinViewer; scope: CheckinScope }) {
  const q = useCheckins(scope);
  const rows = q.data ?? [];
  return (
    <Panel
      title="Quarterly check-in"
      description="Once a quarter, you and your manager go through the plan goals and each confirm it."
    >
      <div data-testid="checkin-panel">
        {q.isLoading ? (
          <div data-testid="checkin-loading" aria-busy="true" className="space-y-2">
            <Skeleton className="h-5 w-40" />
            <Skeleton className="h-16 w-full" />
          </div>
        ) : q.isError ? (
          <div role="alert" data-testid="checkin-error" className="flex flex-wrap items-center justify-between gap-3 rounded-ctl bg-bad-bg px-3 py-2.5 text-sm font-semibold text-bad">
            <span>{errorMessage(q.error)}</span>
            <Button size="sm" variant="outline" data-testid="btn-retry-checkin" onClick={() => void q.refetch()}>
              Try again
            </Button>
          </div>
        ) : rows[0] ? (
          <>
            <Current key={rows[0].period} c={rows[0]} viewer={viewer} scope={scope} />
            <History rows={rows.slice(1)} viewer={viewer} />
          </>
        ) : (
          <EmptyState icon="flag" title="No check-in yet" description="The first quarterly check-in appears when the quarter opens." />
        )}
      </div>
    </Panel>
  );
}
