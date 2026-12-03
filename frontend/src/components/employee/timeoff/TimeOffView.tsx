'use client';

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
  Skeleton,
  useToast,
} from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { ConfirmDialog, ReasonDialog } from '@/components/employee/selfservice/Dialogs';
import { MonthGrid, type DayMark } from '@/components/employee/selfservice/MonthGrid';
import { TabBar, TabPanel } from '@/components/employee/selfservice/TabBar';
import { parseYmd, todayLagos, ymd } from '@/features/selfservice/common';
import { useIsManager } from '@/features/selfservice/hooks';
import {
  useCancelLeave,
  useDecideLeave,
  useHolidays,
  useLeaveBalances,
  useLeaveRequests,
  useTeamCalendar,
  useTeamRequests,
} from '@/features/timeoff/hooks';
import { leaveStatus, type LeaveRequest } from '@/features/timeoff/schemas';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { LeaveRequestDialog } from './LeaveRequestDialog';

const range = (r: { start: string; end: string }) =>
  r.start === r.end ? formatDate(r.start) : `${formatDate(r.start)} to ${formatDate(r.end)}`;

function expand(start: string, end: string): string[] {
  const out: string[] = [];
  for (let d = parseYmd(start); ymd(d) <= end && out.length < 62; d = new Date(d.getTime() + 86_400_000))
    out.push(ymd(d));
  return out;
}

export function TimeOffView() {
  const [tab, setTab] = useState('my-leave');
  const [requesting, setRequesting] = useState(false);
  const balances = useLeaveBalances();
  const isManager = useIsManager('/team/leave/requests', 'timeoff');
  const team = useTeamRequests(isManager);
  const tabs = [
    { id: 'my-leave', label: 'My time off' },
    { id: 'calendar', label: 'Calendar' },
    ...(isManager ? [{ id: 'team-requests', label: 'Team requests', count: team.data?.length }] : []),
  ];

  return (
    <div data-testid="page-time-off" className="space-y-5">
      <PageHeader
        title="Time off"
        description="Balances, requests and who is out."
        actions={
          <Button
            icon="plus"
            data-testid="btn-request-leave"
            onClick={() => setRequesting(true)}
            disabled={!balances.data?.length}
          >
            Request time off
          </Button>
        }
      />
      <Async query={balances} rows={2}>
        {(bs) =>
          bs.length === 0 ? (
            <Card>
              <EmptyState
                icon="cal"
                title="No leave types yet"
                description="Your leave policy has not been assigned. Ask HR."
              />
            </Card>
          ) : (
            <>
              <KpiGrid min={170}>
                {bs.map((b) => (
                  <div key={b.type} data-testid="leave-balance">
                    <Kpi
                      label={b.name}
                      value={`${b.remaining} ${Math.abs(b.remaining) === 1 ? 'day' : 'days'}`}
                      sub={
                        <>
                          {b.allowed} allowed, {b.taken} taken
                          {b.pending ? `, ${b.pending} pending` : ''}
                          {b.carryOver
                            ? `. ${b.carryOver} carried over${b.carryOverExpires ? `, expires ${formatDate(b.carryOverExpires)}` : ''}`
                            : ''}
                        </>
                      }
                    />
                  </div>
                ))}
              </KpiGrid>
              <TabBar tabs={tabs} active={tab} onChange={setTab} label="Time off sections" />
              <TabPanel id="my-leave" active={tab}>
                <MyLeave />
              </TabPanel>
              <TabPanel id="calendar" active={tab}>
                <CalendarTab />
              </TabPanel>
              <TabPanel id="team-requests" active={tab}>
                <TeamRequests />
              </TabPanel>
              <LeaveRequestDialog open={requesting} onClose={() => setRequesting(false)} balances={bs} />
            </>
          )
        }
      </Async>
    </div>
  );
}

function MyLeave() {
  const toast = useToast();
  const reqs = useLeaveRequests();
  const holidays = useHolidays(new Date().getUTCFullYear());
  const cancel = useCancelLeave();
  const [target, setTarget] = useState<LeaveRequest | null>(null);
  const marks = useMemo<DayMark[]>(() => {
    const m: DayMark[] = [];
    for (const r of reqs.data ?? []) {
      const s = r.status.toLowerCase();
      if (s === 'rejected' || s === 'cancelled' || s === 'canceled') continue;
      for (const d of expand(r.start, r.end))
        m.push({
          date: d,
          kind: s === 'approved' || s === 'taken' ? 'leave' : 'pending',
          label: `Your leave (${leaveStatus(r.status).label})`,
        });
    }
    for (const h of holidays.data ?? []) m.push({ date: h.date, kind: 'holiday', label: h.name });
    return m;
  }, [reqs.data, holidays.data]);

  return (
    <div className="grid gap-5 lg:grid-cols-[1fr_340px]">
      <Panel title="My requests" description="Newest first. Pending requests can be cancelled.">
        <Async query={reqs}>
          {(rows) =>
            rows.length === 0 ? (
              <EmptyState
                icon="cal"
                title="No requests yet"
                description="Use Request time off to ask for leave."
              />
            ) : (
              <ul data-testid="list-leave-requests" className="divide-y divide-soft">
                {[...rows]
                  .sort((a, b) => b.start.localeCompare(a.start))
                  .map((r) => {
                    const st = leaveStatus(r.status);
                    const open =
                      ['pending', 'submitted', 'approved'].includes(r.status.toLowerCase()) &&
                      r.end >= todayLagos();
                    return (
                      <li
                        key={r.id}
                        data-testid="row-leave-requests"
                        className="flex flex-wrap items-center justify-between gap-3 py-3"
                      >
                        <div className="min-w-0">
                          <p className="text-sm font-bold">
                            {range(r)}
                            {r.half_day ? (
                              <span className="ml-2 text-xs font-semibold text-muted">
                                ({r.half_day.toUpperCase()} half day)
                              </span>
                            ) : null}
                          </p>
                          <p className="text-[13px] text-muted">
                            {r.type_name ?? r.type}
                            {r.days !== null ? ` · ${r.days} day${r.days === 1 ? '' : 's'}` : ''}
                            {r.approver_name ? ` · ${r.approver_name}` : ''}
                          </p>
                          {r.reason ? <p className="mt-0.5 break-words text-[13px]">{r.reason}</p> : null}
                          {r.decision_note ? (
                            <p className="text-xs text-muted">Reply: {r.decision_note}</p>
                          ) : null}
                        </div>
                        <div className="flex items-center gap-2">
                          <span data-testid="status-leave">
                            <Chip kind={st.kind}>{st.label}</Chip>
                          </span>
                          {open ? (
                            <Button
                              size="sm"
                              variant="outline"
                              data-testid="btn-cancel"
                              onClick={() => setTarget(r)}
                            >
                              Cancel
                            </Button>
                          ) : null}
                        </div>
                      </li>
                    );
                  })}
              </ul>
            )
          }
        </Async>
      </Panel>
      <Panel title="This month" description="Your leave and public holidays.">
        <MonthGrid marks={marks} compact />
        <Legend />
      </Panel>
      <ConfirmDialog
        open={target !== null}
        title="Cancel this request?"
        message={
          target ? `Your request for ${range(target)} will be withdrawn and any days held are returned.` : ''
        }
        confirmLabel="Cancel request"
        danger
        loading={cancel.isPending}
        onClose={() => setTarget(null)}
        onConfirm={() => {
          if (!target) return;
          cancel.mutate(target.id, {
            onSuccess: () => {
              toast.success('Request cancelled');
              setTarget(null);
            },
            onError: (e) => toast.error('Could not cancel', errorMessage(e)),
          });
        }}
      />
    </div>
  );
}

function Legend() {
  return (
    <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted">
      <li className="flex items-center gap-1.5">
        <span className="h-3 w-3 rounded bg-royal" aria-hidden="true" /> Your leave
      </li>
      <li className="flex items-center gap-1.5">
        <span className="h-3 w-3 rounded bg-yellow" aria-hidden="true" /> Pending
      </li>
      <li className="flex items-center gap-1.5">
        <span className="h-3 w-3 rounded bg-good-bg ring-1 ring-good-dot" aria-hidden="true" /> Public holiday
      </li>
      <li className="flex items-center gap-1.5">
        <span className="h-3 w-3 rounded bg-tint ring-1 ring-royal" aria-hidden="true" /> Team member out
      </li>
    </ul>
  );
}

function CalendarTab() {
  const now = new Date();
  const [{ from, to }, setRange] = useState(() => ({
    from: ymd(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1))),
    to: ymd(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 0))),
  }));
  const cal = useTeamCalendar(from, to);
  const year = Number(from.slice(0, 4));
  const holidays = useHolidays(year);
  const marks = useMemo<DayMark[]>(() => {
    const m: DayMark[] = [];
    for (const l of cal.data ?? []) {
      const s = (l.status ?? 'approved').toLowerCase();
      if (s === 'rejected' || s === 'cancelled') continue;
      for (const d of expand(l.start, l.end))
        m.push({ date: d, kind: 'team', label: `${l.employee_name ?? l.name ?? 'Colleague'} out` });
    }
    for (const h of holidays.data ?? []) m.push({ date: h.date, kind: 'holiday', label: h.name });
    return m;
  }, [cal.data, holidays.data]);
  const upcoming = (holidays.data ?? [])
    .filter((h) => h.date >= todayLagos())
    .sort((a, b) => a.date.localeCompare(b.date));
  const all = [...(holidays.data ?? [])].sort((a, b) => a.date.localeCompare(b.date));
  const list = upcoming.length ? upcoming : all;

  return (
    <div className="grid gap-5 lg:grid-cols-[1fr_340px]">
      <Panel title="Team calendar" description="Approved leave across your team and public holidays.">
        {cal.isError ? (
          <p role="alert" className="mb-3 text-[13px] text-bad">
            Team leave could not load. {errorMessage(cal.error)}
          </p>
        ) : null}
        <MonthGrid
          testId="team-calendar"
          marks={marks}
          onMonthChange={(f, t) => setRange({ from: f, to: t })}
        />
        <Legend />
        {cal.isPending ? <Skeleton className="mt-3 h-6 w-40" /> : null}
        {cal.data && cal.data.length > 0 ? (
          <ul className="mt-4 space-y-1 text-[13px]" aria-label="Who is out this month">
            {cal.data.slice(0, 12).map((l, i) => (
              <li key={l.id ?? i} data-testid="team-leave-item">
                <span className="font-bold">{l.employee_name ?? l.name ?? 'Colleague'}</span>{' '}
                <span className="text-muted">{range(l)}</span>
              </li>
            ))}
          </ul>
        ) : null}
      </Panel>
      <Panel title="Public holidays">
        {holidays.isPending ? (
          <Skeleton className="h-20 w-full" />
        ) : list.length === 0 ? (
          <EmptyState icon="cal" title="No holidays listed" />
        ) : (
          <ul className="divide-y divide-soft">
            {list.slice(0, 10).map((h) => (
              <li key={h.id} data-testid="holiday" className="flex justify-between gap-3 py-2 text-sm">
                <span className="font-semibold">{h.name}</span>
                <span className="text-muted">{formatDate(h.date)}</span>
              </li>
            ))}
          </ul>
        )}
      </Panel>
    </div>
  );
}

function TeamRequests() {
  const toast = useToast();
  const q = useTeamRequests(true);
  const decide = useDecideLeave();
  const [rejecting, setRejecting] = useState<LeaveRequest | null>(null);
  const [err, setErr] = useState<string | null>(null);
  return (
    <Panel title="Team requests" description="Leave waiting for your decision.">
      <Async query={q}>
        {(rows) =>
          rows.length === 0 ? (
            <EmptyState
              icon="check"
              title="Nothing waiting"
              description="New requests from your team show up here."
            />
          ) : (
            <ul data-testid="list-team-leave" className="divide-y divide-soft">
              {rows.map((r) => (
                <li
                  key={r.id}
                  data-testid="row-team-leave"
                  className="flex flex-wrap items-center justify-between gap-3 py-3"
                >
                  <div className="min-w-0">
                    <p className="text-sm font-bold">{r.employee_name ?? 'Team member'}</p>
                    <p className="text-[13px] text-muted">
                      {range(r)} · {r.type_name ?? r.type}
                      {r.days !== null ? ` · ${r.days} days` : ''}
                    </p>
                    {r.reason ? <p className="break-words text-[13px]">{r.reason}</p> : null}
                  </div>
                  <div className="flex gap-2">
                    <Button
                      size="sm"
                      data-testid="btn-approve"
                      loading={
                        decide.isPending &&
                        decide.variables?.id === r.id &&
                        decide.variables.action === 'approve'
                      }
                      onClick={() =>
                        decide.mutate(
                          { id: r.id, action: 'approve' },
                          {
                            onSuccess: () => toast.success('Leave approved'),
                            onError: (e) => toast.error('Could not approve', errorMessage(e)),
                          },
                        )
                      }
                    >
                      Approve
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      data-testid="btn-reject"
                      onClick={() => {
                        setErr(null);
                        setRejecting(r);
                      }}
                    >
                      Reject
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
      <ReasonDialog
        open={rejecting !== null}
        title="Reject this request"
        confirmLabel="Reject request"
        loading={decide.isPending}
        error={err}
        onClose={() => setRejecting(null)}
        onSubmit={(reason) => {
          if (!rejecting) return;
          decide.mutate(
            { id: rejecting.id, action: 'reject', reason },
            {
              onSuccess: () => {
                toast.success('Leave rejected');
                setRejecting(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          );
        }}
      />
    </Panel>
  );
}
