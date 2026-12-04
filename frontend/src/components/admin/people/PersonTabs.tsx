'use client';

import { useEffect, useState, type ReactNode } from 'react';
import {
  Button,
  Chip,
  EmptyState,
  Panel,
  Progress,
  Table,
  TBody,
  Td,
  Th,
  THead,
  Tr,
  useToast,
  type ChipKind,
} from '@/components/ui';
import { useInvitePerson, useRefData, useUpdatePerson } from '@/features/people/hooks';
import type { PersonDetail } from '@/features/people/schemas';
import { Can } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate, formatDateTime, formatMoney } from '@/lib/format';
import { FormField, SelectField, TextField } from './form';
import { StatusChip } from './status';

export function Dl({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="grid gap-x-8 gap-y-4 sm:grid-cols-2">
      {rows.map(([k, v]) => (
        <div key={k} className="min-w-0">
          <dt className="text-xs font-bold text-muted">{k}</dt>
          <dd className="mt-0.5 break-words text-sm font-semibold">{v == null || v === '' ? '-' : v}</dd>
        </div>
      ))}
    </dl>
  );
}

const dateOrDash = (s: string | null | undefined) => (s ? formatDate(s) : '-');

export function OverviewTab({
  p,
  onReveal,
  revealed,
}: {
  p: PersonDetail;
  onReveal: (f: string, label: string) => void;
  revealed: Record<string, string>;
}) {
  const o = p.overview ?? {};
  return (
    <div className="flex flex-col gap-5">
      <Panel title="Personal details">
        <Dl
          rows={[
            ['Legal name', o.legal_name ?? `${p.first_name} ${p.last_name}`],
            ['Date of birth', dateOrDash(o.date_of_birth)],
            ['Work email', o.work_email ?? p.email],
            ['Phone', o.phone],
            ['Home address', o.home_address],
            ['Emergency contact', o.emergency_contact],
            [
              'National ID',
              <SensitiveValue
                key="nid"
                masked={o.national_id_masked}
                value={revealed.national_id}
                field="national_id"
                label="National ID"
                onReveal={onReveal}
              />,
            ],
            [
              'Tax ID',
              <SensitiveValue
                key="tid"
                masked={o.tax_id_masked}
                value={revealed.tax_id}
                field="tax_id"
                label="Tax ID"
                onReveal={onReveal}
              />,
            ],
          ]}
        />
        <p className="mt-4 text-xs text-muted">National ID and tax ID are masked. Viewing them is logged.</p>
      </Panel>
    </div>
  );
}

export function SensitiveValue({
  masked,
  value,
  field,
  label,
  onReveal,
}: {
  masked: string | null | undefined;
  value: string | undefined;
  field: string;
  label: string;
  onReveal: (f: string, label: string) => void;
}) {
  return (
    <span className="flex items-center gap-3">
      <span data-testid={`sensitive-${field}`} className="font-mono">
        {value ?? masked ?? '••••'}
      </span>
      <Can permission="people:reveal">
        {value ? null : (
          <Button
            size="sm"
            variant="outline"
            data-testid={`btn-reveal-${field}`}
            aria-label={`Reveal ${label}`}
            onClick={() => onReveal(field, label)}
          >
            Reveal
          </Button>
        )}
      </Can>
    </span>
  );
}

export function JobTab({ p }: { p: PersonDetail }) {
  const toast = useToast();
  const j = p.job ?? {};
  const base = {
    job_title: j.job_title ?? p.job_title ?? '',
    department: j.department ?? p.department ?? '',
    location: j.location ?? p.location ?? '',
    employment_type: j.employment_type ?? p.employment_type ?? '',
    probation_end: (j.probation_end ?? p.probation_end ?? '').slice(0, 10),
  };
  const [editing, setEditing] = useState(false);
  const [v, setV] = useState(base);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const departments = useRefData('departments');
  const update = useUpdatePerson(p.id);
  useEffect(() => {
    if (!editing) setV(base);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p, editing]);
  const set = (k: keyof typeof base) => (val: string) => setV((s) => ({ ...s, [k]: val }));

  const save = () => {
    if (!v.job_title.trim()) return setErrors({ job_title: 'Job title is required' });
    const body: Record<string, unknown> = {};
    for (const k of Object.keys(base) as (keyof typeof base)[]) {
      if (v[k] !== base[k]) body[k] = v[k] === '' ? null : v[k];
    }
    if (Object.keys(body).length === 0) return setEditing(false);
    update.mutate(body, {
      onSuccess: () => {
        toast.success('Job details saved');
        setErrors({});
        setEditing(false);
      },
      onError: (e) => {
        if (isApiError(e) && e.isValidation && Object.keys(e.fieldErrors).length) setErrors(e.fieldErrors);
        else toast.error('Could not save', errorMessage(e));
      },
    });
  };

  return (
    <Panel
      title="Job"
      actions={
        <Can permission="people:write">
          {editing ? (
            <>
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-cancel"
                onClick={() => {
                  setEditing(false);
                  setErrors({});
                }}
              >
                Cancel
              </Button>
              <Button size="sm" data-testid="btn-save" loading={update.isPending} onClick={save}>
                Save
              </Button>
            </>
          ) : (
            <Button
              size="sm"
              variant="outline"
              icon="user"
              data-testid="btn-edit"
              onClick={() => setEditing(true)}
            >
              Edit record
            </Button>
          )}
        </Can>
      }
    >
      {editing ? (
        <form
          className="grid gap-4 sm:grid-cols-2"
          onSubmit={(e) => {
            e.preventDefault();
            save();
          }}
          noValidate
        >
          <TextField
            name="job_title"
            label="Job title"
            required
            value={v.job_title}
            onChange={set('job_title')}
            error={errors.job_title}
          />
          <FormField name="department" label="Department" error={errors.department}>
            {(pr) => (
              <>
                <input
                  {...pr}
                  list="job-dept-options"
                  value={v.department}
                  onChange={(e) => set('department')(e.target.value)}
                />
                <datalist id="job-dept-options">
                  {(departments.data ?? []).map((d) => (
                    <option key={d.id} value={d.name} />
                  ))}
                </datalist>
              </>
            )}
          </FormField>
          <TextField
            name="location"
            label="Location"
            value={v.location}
            onChange={set('location')}
            error={errors.location}
          />
          <SelectField
            name="employment_type"
            label="Employment type"
            value={v.employment_type}
            onChange={set('employment_type')}
            placeholder="Not set"
            options={['full_time', 'part_time', 'contract', 'intern'].map((x) => ({
              value: x,
              label: x.replace('_', ' ').replace(/^./, (c) => c.toUpperCase()),
            }))}
            error={errors.employment_type}
          />
          <TextField
            name="probation_end"
            label="Probation ends"
            type="date"
            value={v.probation_end}
            onChange={set('probation_end')}
            error={errors.probation_end}
          />
          <button type="submit" className="sr-only">
            Save
          </button>
        </form>
      ) : (
        <Dl
          rows={[
            ['Job title', base.job_title],
            ['Department', base.department],
            ['Grade', j.grade ?? p.grade],
            ['Cost centre', j.cost_centre ?? p.cost_centre],
            ['Entity', p.entity_name],
            ['Location', base.location],
            ['Reports to', j.manager_name ?? p.manager_name],
            ['Employment type', base.employment_type ? base.employment_type.replace('_', ' ') : null],
            ['Start date', dateOrDash(j.start_date ?? p.start_date)],
            ['Probation ends', dateOrDash(base.probation_end)],
          ]}
        />
      )}
    </Panel>
  );
}

export function PayTab({
  p,
  revealed,
  onReveal,
}: {
  p: PersonDetail;
  revealed: Record<string, string>;
  onReveal: (f: string, label: string) => void;
}) {
  const pay = p.pay;
  if (!pay)
    return (
      <EmptyState
        icon="lock"
        title="No pay record"
        description="Pay details appear once a salary is set up."
      />
    );
  const cur = pay.currency ?? 'NGN';
  return (
    <Panel title="Pay and bank details" description="Restricted. Every view is logged with your name.">
      <Dl
        rows={[
          [
            'Base salary',
            revealed.salary ? (
              <span data-testid="sensitive-salary" key="s">
                {revealed.salary}
              </span>
            ) : pay.base_salary != null ? (
              <span data-testid="sensitive-salary" key="s">
                {formatMoney(pay.base_salary, cur)}
              </span>
            ) : (
              <SensitiveValue
                key="s"
                masked="Hidden"
                value={undefined}
                field="salary"
                label="salary"
                onReveal={onReveal}
              />
            ),
          ],
          ['Currency', cur],
          ['Pay group', pay.pay_group],
          ['Frequency', pay.pay_frequency],
          ['Bank', pay.bank_name],
          [
            'Account number',
            <SensitiveValue
              key="b"
              masked={pay.bank_account_masked}
              value={revealed.bank_account}
              field="bank_account"
              label="account number"
              onReveal={onReveal}
            />,
          ],
          [
            'Tax ID',
            <SensitiveValue
              key="t"
              masked={pay.tax_id_masked}
              value={revealed.tax_id}
              field="tax_id"
              label="tax ID"
              onReveal={onReveal}
            />,
          ],
          [
            'Pension PIN',
            <SensitiveValue
              key="pp"
              masked={pay.pension_pin_masked}
              value={revealed.pension_pin}
              field="pension_pin"
              label="pension PIN"
              onReveal={onReveal}
            />,
          ],
        ]}
      />
      <p className="mt-4 text-xs text-muted">
        Bank changes wait 3 working days before they reach a pay run, and the account name is checked first.
      </p>
    </Panel>
  );
}

const docKind = (s?: string | null): ChipKind =>
  /verif|signed|ok|valid/i.test(s ?? '')
    ? 'good'
    : /expire|pending|missing/i.test(s ?? '')
      ? 'warn'
      : 'neutral';

export function DocumentsTab({ p }: { p: PersonDetail }) {
  if (p.documents.length === 0)
    return (
      <EmptyState
        icon="doc"
        title="No documents"
        description="Contracts and IDs appear here once uploaded."
      />
    );
  return (
    <Table caption="Documents" minWidth={520}>
      <THead>
        <Tr>
          <Th>Document</Th>
          <Th>Status</Th>
          <Th>Expires</Th>
        </Tr>
      </THead>
      <TBody>
        {p.documents.map((d) => (
          <Tr key={d.id} data-testid="row-document">
            <Td className="font-bold">{d.name}</Td>
            <Td>{d.status ? <Chip kind={docKind(d.status)}>{d.status}</Chip> : '-'}</Td>
            <Td>{dateOrDash(d.expires_at)}</Td>
          </Tr>
        ))}
      </TBody>
    </Table>
  );
}

export function TimeOffTab({ p }: { p: PersonDetail }) {
  const t = p.time_off;
  if (!t || (t.balances.length === 0 && t.requests.length === 0))
    return <EmptyState icon="cal" title="No leave activity" />;
  return (
    <div className="flex flex-col gap-5">
      <Panel title="Balances">
        <ul className="grid gap-3 sm:grid-cols-3">
          {t.balances.map((b) => (
            <li key={b.type} className="rounded-xl border border-line p-4">
              <p className="text-xs font-bold text-muted">{b.type}</p>
              <p className="text-2xl font-extrabold">
                {b.balance} <span className="text-sm font-semibold text-muted">{b.unit ?? 'days'}</span>
              </p>
            </li>
          ))}
        </ul>
      </Panel>
      {t.requests.length ? (
        <Panel title="Recent requests">
          <ul className="divide-y divide-soft">
            {t.requests.map((r) => (
              <li key={r.id} className="flex items-center gap-3 py-2.5 text-sm">
                <span className="flex-1 font-bold">{r.type}</span>
                <span className="text-muted">
                  {dateOrDash(r.from)} to {dateOrDash(r.to)}
                </span>
                <Chip kind="neutral">{r.status ?? 'pending'}</Chip>
              </li>
            ))}
          </ul>
        </Panel>
      ) : null}
    </div>
  );
}

export function DevicesTab({ p }: { p: PersonDetail }) {
  if (p.devices.length === 0) return <EmptyState icon="laptop" title="No devices assigned" />;
  return (
    <ul className="divide-y divide-soft rounded-xl border border-line bg-white">
      {p.devices.map((d) => (
        <li key={d.id} className="flex items-center gap-3 px-4 py-3 text-sm">
          <div className="flex-1">
            <p className="font-bold">{d.name}</p>
            <p className="text-xs text-muted">
              {d.tag ? `${d.tag} · ` : ''}Issued {dateOrDash(d.issued_at)}
            </p>
          </div>
          {d.status ? (
            <Chip kind={/ack/i.test(d.status) && !/pending/i.test(d.status) ? 'good' : 'warn'}>
              {d.status}
            </Chip>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

export function LearningTab({ p }: { p: PersonDetail }) {
  const l = p.learning;
  if (!l || (l.total === 0 && l.items.length === 0))
    return <EmptyState icon="book" title="No courses assigned" />;
  return (
    <Panel
      title="Mandatory courses"
      description={`${l.done} of ${l.total} done${l.next_due ? ` · Next due ${l.next_due}` : ''}`}
    >
      <Progress value={l.done} max={l.total || 1} label="Mandatory courses completed" />
      <ul className="mt-4 divide-y divide-soft">
        {l.items.map((i) => (
          <li key={i.title} className="flex items-center gap-3 py-2.5 text-sm">
            <span className="flex-1 font-bold">{i.title}</span>
            {i.due ? <span className="text-muted">Due {dateOrDash(i.due)}</span> : null}
            <Chip kind={/done|complete/i.test(i.status ?? '') ? 'good' : 'warn'}>
              {i.status ?? 'Assigned'}
            </Chip>
          </li>
        ))}
      </ul>
    </Panel>
  );
}

export function PerformanceTab({ p }: { p: PersonDetail }) {
  const f = p.performance;
  if (!f) return <EmptyState icon="star" title="No performance data yet" />;
  return (
    <Panel title="Performance" description={f.cycle ?? undefined}>
      <Dl
        rows={[
          ['Latest rating', f.rating],
          ['Goals progress', f.goals_progress != null ? `${f.goals_progress}%` : null],
        ]}
      />
      {f.reviews.length ? (
        <ul className="mt-4 divide-y divide-soft">
          {f.reviews.map((r, i) => (
            <li key={i} className="flex items-center gap-3 py-2.5 text-sm">
              <span className="flex-1 font-bold">{r.cycle}</span>
              <span className="text-muted">{r.rating ?? '-'}</span>
              <Chip kind="neutral">{r.status ?? '-'}</Chip>
            </li>
          ))}
        </ul>
      ) : null}
    </Panel>
  );
}

const LOGIN: Record<string, { kind: ChipKind; label: string }> = {
  none: { kind: 'neutral', label: 'No login' },
  invited: { kind: 'warn', label: 'Invited' },
  active: { kind: 'good', label: 'Active' },
  disabled: { kind: 'bad', label: 'Disabled' },
};

function SignInPanel({ p }: { p: PersonDetail }) {
  const toast = useToast();
  const invite = useInvitePerson(p.id);
  const [link, setLink] = useState<string | null>(null);
  const login = p.login ?? { status: 'none' as const };
  const chip = LOGIN[login.status] ?? LOGIN.none!;
  const canInvite = (login.status === 'none' || login.status === 'invited') && p.status !== 'terminated';
  const generate = async () => {
    try {
      const r = await invite.mutateAsync();
      setLink(r.invite_link ?? null);
      if (r.invite_link) {
        toast.success(
          'Invite link ready',
          'Copy it and send it to the person. Any earlier link no longer works.',
        );
      } else {
        toast.success('Invitation emailed', `Sent to ${r.sent_to ?? 'the person'}. Any earlier link no longer works.`);
      }
    } catch (err) {
      toast.error('Could not create the invite', isApiError(err) ? err.message : errorMessage(err));
    }
  };
  const copy = async () => {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link);
      toast.success('Link copied');
    } catch {
      toast.error('Copy failed', 'Select the link and copy it by hand.');
    }
  };
  return (
    <div data-testid="panel-signin">
      <Panel title="Sign-in">
        <div className="flex flex-wrap items-center gap-3">
          <StatusChip thing="login" kind={chip.kind} label={chip.label} />
          {login.status === 'invited' && login.invite_expires_at ? (
            <span className="text-xs text-muted" data-testid="invite-expiry">
              {login.invite_expired ? 'Invite expired ' : 'Invite expires '}
              {formatDateTime(login.invite_expires_at)}
            </span>
          ) : null}
          {login.status === 'invited' && !login.invite_expires_at ? (
            <span className="text-xs text-muted">No invite link yet.</span>
          ) : null}
          {login.status === 'active' && login.last_login_at ? (
            <span className="text-xs text-muted">Last sign-in {formatDateTime(login.last_login_at)}</span>
          ) : null}
          {login.status === 'disabled' ? (
            <span className="text-xs text-muted">
              Access was revoked. Re-enable the user in Settings to restore it.
            </span>
          ) : null}
          <Can permission="people:write">
            {canInvite ? (
              <Button
                size="sm"
                variant="outline"
                className="ml-auto"
                loading={invite.isPending}
                onClick={generate}
                data-testid="btn-generate-invite"
              >
                {login.status === 'none' ? 'Create login and invite link' : 'Generate new invite link'}
              </Button>
            ) : null}
          </Can>
        </div>
        {link ? (
          <div
            className="mt-4 flex flex-col gap-2 sm:flex-row sm:items-center"
            data-testid="invite-link-block"
          >
            <input
              readOnly
              value={link}
              aria-label="Invite link"
              data-testid="invite-link"
              className="min-w-0 flex-1 rounded-ctl border border-line bg-white px-3 py-2 font-mono text-xs"
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button size="sm" onClick={copy} data-testid="btn-copy-invite">
              Copy link
            </Button>
          </div>
        ) : null}
      </Panel>
    </div>
  );
}

export function AccessTab({ p }: { p: PersonDetail }) {
  return (
    <div className="flex flex-col gap-5">
      <SignInPanel p={p} />
      {p.access.length === 0 ? (
        <EmptyState
          icon="link"
          title="No app accounts"
          description="Accounts are created by the joiner automation."
        />
      ) : (
        <ul className="divide-y divide-soft rounded-xl border border-line bg-white">
          {p.access.map((a) => (
            <li key={a.provider} className="flex items-center gap-3 px-4 py-3 text-sm">
              <div className="flex-1">
                <p className="font-bold">{a.name ?? a.provider}</p>
                {a.detail ? <p className="text-xs text-muted">{a.detail}</p> : null}
              </div>
              <StatusChip
                thing="app"
                kind={
                  /active|created|success/i.test(a.status ?? '')
                    ? 'good'
                    : /fail/i.test(a.status ?? '')
                      ? 'bad'
                      : 'warn'
                }
                label={a.status ?? 'Unknown'}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function HistoryTab({ p }: { p: PersonDetail }) {
  if (p.history.length === 0) return <EmptyState icon="clock" title="No history yet" />;
  return (
    <Table caption="Employment history" minWidth={560}>
      <THead>
        <Tr>
          <Th>Effective</Th>
          <Th>Change</Th>
          <Th>By</Th>
        </Tr>
      </THead>
      <TBody>
        {p.history.map((h, i) => (
          <Tr key={h.id ?? i} data-testid="row-history">
            <Td className="whitespace-nowrap">
              {h.effective_at ? formatDate(h.effective_at) : h.at ? formatDateTime(h.at) : '-'}
            </Td>
            <Td className="font-semibold">{h.change ?? h.description ?? h.action ?? h.field ?? '-'}</Td>
            <Td>{h.by ?? h.actor ?? h.approved_by ?? 'System'}</Td>
          </Tr>
        ))}
      </TBody>
    </Table>
  );
}
