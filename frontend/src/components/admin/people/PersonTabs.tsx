'use client';

import { useState, type ReactNode } from 'react';
import {
  Button,
  ButtonLink,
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
  type IconName,
} from '@/components/ui';
import {
  useCancelScheduled,
  useDocumentAction,
  useDownloadPersonDocument,
  useInvitePerson,
  useLoginUser,
  useRemoveDependant,
  useRemoveEmergencyContact,
  useSetLoginStatus,
} from '@/features/people/hooks';
import { useEmployeePay, useResolvedPay, useSetEmployeePay } from '@/features/admin-payroll/hooks';
import type { PersonDetail } from '@/features/people/schemas';
import { Can, useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate, formatDateTime, formatMoney } from '@/lib/format';
import { ConfirmDialog } from './form';
import { PensionDialog, SetPayDialog, pensionSummary } from './PayDialogs';
import {
  AdjustLeaveDialog,
  AssignCourseDialog,
  AssignDeviceDialog,
  BankDialog,
  DocumentDialog,
  EditAddressDialog,
  EditContactDialog,
  EditJobDialog,
  EditPersonalDialog,
  DependantDialog,
  EmergencyContactDialog,
  HealthDialog,
  HistoryNoteDialog,
  LoginRolesDialog,
  NextOfKinDialog,
  RejectDocumentDialog,
  TaxPensionDialog,
} from './PersonTabDialogs.lazy';
import { StatusChip } from './status';

const LABELS: Record<string, string> = {
  male: 'Male', female: 'Female', other: 'Other', prefer_not_to_say: 'Prefer not to say',
  single: 'Single', married: 'Married', divorced: 'Divorced', widowed: 'Widowed', separated: 'Separated',
  spouse: 'Spouse', child: 'Child', parent: 'Parent', sibling: 'Sibling',
};
const pretty = (v: string | null | undefined) => (v ? (LABELS[v] ?? v) : undefined);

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

const LEFT = 'This person has left. Only name and contact details can still be corrected.';

/** A tab-header action. Hidden without the permission is handled by the caller; `reason` disables it and says why. */
function Act({
  icon,
  testId,
  onClick,
  reason,
  variant = 'outline',
  children,
}: {
  icon?: IconName;
  testId: string;
  onClick: () => void;
  reason?: string | undefined;
  variant?: 'primary' | 'outline' | 'danger';
  children: ReactNode;
}) {
  return (
    <Button
      variant={variant}
      {...(icon ? { icon } : {})}
      className="min-h-11"
      data-testid={testId}
      aria-disabled={reason ? true : undefined}
      title={reason}
      onClick={reason ? undefined : onClick}
    >
      {children}
      {reason ? <span className="sr-only"> (unavailable: {reason})</span> : null}
    </Button>
  );
}

/** Row action inside a table: 44px high on small screens. */
function RowAct({ testId, label, onClick, danger, disabled }: { testId: string; label: string; onClick: () => void; danger?: boolean; disabled?: boolean }) {
  return (
    <Button size="sm" variant={danger ? 'danger' : 'outline'} className="max-sm:min-h-11" data-testid={testId} aria-label={label} disabled={disabled} onClick={onClick}>
      {label.split(' ')[0]}
    </Button>
  );
}

/** Shown to people who can read the tab but not change it. */
function ReadOnlyNote({ need }: { need: string }) {
  return (
    <p data-testid="readonly-note" className="rounded-ctl bg-tint px-3 py-2 text-[13px] text-muted">
      You can view this tab. Changing it needs the {need} permission.
    </p>
  );
}

function usePerm(perm: string) {
  const { can } = useSession();
  return can(perm);
}

function Reason({ children }: { children: ReactNode }) {
  return (
    <p data-testid="action-reason" className="mb-3 text-[13px] text-muted">
      {children}
    </p>
  );
}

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
  const canWrite = usePerm('people:write');
  const toast = useToast();
  const [dlg, setDlg] = useState<'personal' | 'contact' | 'address' | 'emergency' | 'remove' | 'health' | 'kin' | 'dependant' | null>(null);
  const removeDep = useRemoveDependant(p.id);
  const deps = p.dependants ?? [];
  const close = () => setDlg(null);
  const removeEc = useRemoveEmergencyContact(p.id);
  const [removeError, setRemoveError] = useState<string | null>(null);
  const [removing, setRemoving] = useState(false);
  const hasEc = Boolean(o.emergency_contact_name || o.emergency_contact_phone);
  const hasAddress = Boolean(o.home_address);
  return (
    <div className="flex flex-col gap-5">
      {canWrite ? null : <ReadOnlyNote need="people:write" />}
      <Panel
        title="Personal details"
        actions={canWrite ? <Act icon="edit" testId="btn-edit-personal" onClick={() => setDlg('personal')}>Edit personal details</Act> : null}
      >
        <Dl
          rows={[
            ['Legal name', o.legal_name ?? `${p.first_name} ${p.last_name}`],
            ['Gender', pretty(o.gender)],
            ['Marital status', pretty(o.marital_status)],
            ['Nationality', o.nationality],
            ['State of origin', o.state_of_origin],
            ['Local government area', o.lga],
            ['Date of birth', o.date_of_birth ? dateOrDash(o.date_of_birth) : o.date_of_birth_masked ? 'On file (hidden)' : '-'],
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

      <Panel
        title="Contact"
        actions={canWrite ? <Act icon="edit" testId="btn-edit-contact" onClick={() => setDlg('contact')}>Edit contact details</Act> : null}
      >
        <Dl rows={[['Work email', o.work_email ?? p.email], ['Personal email', o.personal_email], ['Phone', o.phone], ['Alternate phone', o.alternate_phone]]} />
      </Panel>

      <Panel
        title="Home address"
        actions={
          canWrite && hasAddress ? (
            <Act icon="edit" testId="btn-edit-address" onClick={() => setDlg('address')}>Edit address</Act>
          ) : null
        }
      >
        {hasAddress ? (
          <>
            <p data-testid="value-address" className="whitespace-pre-line text-sm font-semibold">{o.home_address}</p>
            {o.city || o.state || o.country_of_residence ? (
              <p data-testid="value-locality" className="mt-1 text-sm text-muted">{[o.city, o.state, o.country_of_residence].filter(Boolean).join(', ')}</p>
            ) : null}
          </>
        ) : (
          <EmptyState
            icon="pin"
            title="No home address"
            description="Add where this person lives for contracts and statutory forms."
            action={canWrite ? <Act variant="primary" icon="plus" testId="btn-add-address" onClick={() => setDlg('address')}>Add home address</Act> : undefined}
          />
        )}
      </Panel>

      <Panel
        title="Emergency contact"
        actions={
          canWrite && hasEc ? (
            <>
              <Act icon="edit" testId="btn-edit-emergency" onClick={() => setDlg('emergency')}>Edit emergency contact</Act>
              <Act variant="danger" icon="trash" testId="btn-remove-emergency" onClick={() => { setRemoveError(null); setDlg('remove'); }}>Remove</Act>
            </>
          ) : null
        }
      >
        {hasEc ? (
          <Dl rows={[['Name', o.emergency_contact_name], ['Relationship', o.emergency_contact_relationship], ['Phone', o.emergency_contact_phone]]} />
        ) : (
          <EmptyState
            icon="phone"
            title="No emergency contact"
            description="Someone to call if something happens at work."
            action={canWrite ? <Act variant="primary" icon="plus" testId="btn-add-emergency" onClick={() => setDlg('emergency')}>Add emergency contact</Act> : undefined}
          />
        )}
      </Panel>

      <Panel
        title="Health"
        description="Blood group and genotype. Only HR can see this."
        actions={canWrite ? <Act icon="edit" testId="btn-edit-health" onClick={() => setDlg('health')}>Edit health information</Act> : null}
      >
        <Dl rows={[['Blood group', o.blood_group], ['Genotype', o.genotype]]} />
      </Panel>

      <Panel
        title="Next of kin"
        actions={canWrite ? <Act icon={o.next_of_kin_name ? 'edit' : 'plus'} testId="btn-edit-kin" onClick={() => setDlg('kin')}>{o.next_of_kin_name ? 'Edit next of kin' : 'Add next of kin'}</Act> : null}
      >
        {o.next_of_kin_name ? (
          <Dl rows={[['Name', o.next_of_kin_name], ['Relationship', o.next_of_kin_relationship], ['Phone', o.next_of_kin_phone], ['Address', o.next_of_kin_address]]} />
        ) : (
          <EmptyState icon="people" title="No next of kin" description="Who we contact about this person's affairs." />
        )}
      </Panel>

      <Panel
        title="Dependants"
        description="Family members for medical cover and benefits."
        actions={canWrite ? <Act icon="plus" testId="btn-add-dependant" onClick={() => setDlg('dependant')}>Add dependant</Act> : null}
      >
        {deps.length === 0 ? (
          <EmptyState icon="people" title="No dependants on record" />
        ) : (
          <ul data-testid="dependants" className="divide-y divide-soft">
            {deps.map((d) => (
              <li key={d.id} data-testid="row-dependant" className="flex items-center justify-between gap-3 py-2.5">
                <div className="min-w-0">
                  <p className="text-sm font-bold">{d.full_name}</p>
                  <p className="text-xs text-muted">
                    {[pretty(d.relationship), d.date_of_birth ? `Born ${formatDate(d.date_of_birth)}` : null, pretty(d.gender)].filter(Boolean).join(' · ')}
                  </p>
                </div>
                {canWrite ? (
                  <Act variant="danger" icon="trash" testId="btn-remove-dependant" onClick={() => void removeDep.mutateAsync(d.id).then(() => toast.success('Dependant removed'), (e) => toast.error('Could not remove', errorMessage(e)))}>
                    Remove
                  </Act>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </Panel>

      <HealthDialog person={p} open={dlg === 'health'} onClose={close} />
      <NextOfKinDialog person={p} open={dlg === 'kin'} onClose={close} />
      <DependantDialog person={p} open={dlg === 'dependant'} onClose={close} />
      <EditPersonalDialog person={p} open={dlg === 'personal'} onClose={close} />
      <EditContactDialog person={p} open={dlg === 'contact'} onClose={close} />
      <EditAddressDialog person={p} open={dlg === 'address'} onClose={close} />
      <EmergencyContactDialog person={p} open={dlg === 'emergency'} onClose={close} />
      <ConfirmDialog
        open={dlg === 'remove'}
        onClose={close}
        title="Remove emergency contact"
        description={`Remove ${o.emergency_contact_name ?? 'the emergency contact'} from this record.`}
        confirmLabel="Remove"
        danger
        loading={removing}
        onConfirm={async () => {
          setRemoving(true);
          setRemoveError(null);
          try {
            await removeEc();
            toast.success('Emergency contact removed');
            close();
          } catch (e) {
            setRemoveError(errorMessage(e));
          } finally {
            setRemoving(false);
          }
        }}
      >
        {removeError ? <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">{removeError}</p> : null}
      </ConfirmDialog>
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

export function JobTab({ p, onPromote, onTransfer }: { p: PersonDetail; onPromote?: () => void; onTransfer?: () => void }) {
  const canWrite = usePerm('people:write');
  const [edit, setEdit] = useState(false);
  const j = p.job ?? {};
  const left = /terminat/i.test(p.status ?? '');
  const exiting = left || /leav|exit|offboard/i.test(p.status ?? '');
  const jobReason = left ? LEFT : undefined;
  const flowReason = exiting ? 'This person is leaving or has left.' : undefined;
  return (
    <>
      <Panel
        title="Job"
        actions={
          canWrite ? (
            <>
              <Act icon="edit" testId="btn-edit" reason={jobReason} onClick={() => setEdit(true)}>Edit job details</Act>
              {onPromote ? <Act testId="btn-job-promote" reason={flowReason} onClick={onPromote}>Promote</Act> : null}
              {onTransfer ? <Act testId="btn-job-transfer" reason={flowReason} onClick={onTransfer}>Transfer</Act> : null}
            </>
          ) : null
        }
      >
        {canWrite ? null : <ReadOnlyNote need="people:write" />}
        {jobReason && canWrite ? <Reason>{jobReason}</Reason> : null}
        <Dl
          rows={[
            ['Job title', j.job_title ?? p.job_title],
            ['Department', (j as { department_path?: string }).department_path ?? j.department ?? p.department],
            ['Grade', j.grade ?? p.grade],
            ['Cost centre', j.cost_centre ?? p.cost_centre],
            ['Entity', p.entity_name],
            ['Location', j.location ?? p.location],
            ['Reports to', j.manager_name ?? p.manager_name],
            ['Employment type', (j.employment_type ?? p.employment_type)?.replace('_', ' ')],
            ['Start date', dateOrDash(j.start_date ?? p.start_date)],
            ['Probation ends', dateOrDash(j.probation_end ?? p.probation_end)],
            ['End date', dateOrDash(p.last_day)],
          ]}
        />
      </Panel>
      <EditJobDialog person={p} open={edit} onClose={() => setEdit(false)} />
    </>
  );
}

/**
 * Pay of one employee: the gross amount, where it came from (a pay structure or typed in), and the buttons to set
 * it or fill it from the pay structure for their level and department. Needs payroll access.
 */
function PayPanel({ p, currency }: { p: PersonDetail; currency: string }) {
  const { can, canAny } = useSession();
  const canRead = canAny(['payroll:run', 'payroll:read']);
  const canSet = can('payroll:run');
  const [open, setOpen] = useState(false);
  const [pensionOpen, setPensionOpen] = useState(false);
  const profile = useEmployeePay(p.id, canRead);
  const resolved = useResolvedPay({ employee_id: p.id }, canRead);
  const apply = useSetEmployeePay(p.id);
  const pf = profile.data ?? null;
  const cur = pf?.currency || currency;
  const suggested = resolved.data?.found ? (resolved.data.gross_minor ?? null) : null;
  const differs = pf !== null && suggested !== null && pf.gross_minor !== suggested;
  const fromStructure = pf?.pay_source === 'scale';
  return (
    <Panel
      title="Pay"
      description="Gross pay per month. Visible to people with payroll access; every change is logged."
      actions={
        canSet ? (
          <div className="flex flex-wrap gap-2">
            {suggested !== null && (pf === null || differs) ? (
              <Act icon="check" variant="outline" testId="btn-apply-structure" onClick={() => apply.mutate({ apply_scale: true })}>
                {pf === null ? 'Use pay structure' : 'Apply pay structure'}
              </Act>
            ) : null}
            <Act icon={pf === null ? 'plus' : 'edit'} variant={pf === null ? 'primary' : 'outline'} testId="btn-set-pay" onClick={() => setOpen(true)}>
              {pf === null ? 'Set pay' : 'Edit pay'}
            </Act>
          </div>
        ) : null
      }
    >
      {!canRead ? (
        <p className="text-sm text-muted">Pay needs payroll access.</p>
      ) : profile.isLoading ? (
        <p className="text-sm text-muted">Loading pay...</p>
      ) : (
        <>
          <Dl
            rows={[
              [
                'Gross pay per month',
                pf ? (
                  <span key="g" data-testid="pay-gross" className="font-mono font-bold">
                    {formatMoney(pf.gross_minor ?? 0, cur)}
                  </span>
                ) : (
                  <span key="g" data-testid="pay-none">Not set yet</span>
                ),
              ],
              [
                'Source',
                pf ? (
                  <Chip key="s" kind={fromStructure ? 'good' : 'neutral'} data-testid="pay-source">
                    {fromStructure ? 'From pay structure' : 'Set by hand'}
                  </Chip>
                ) : (
                  '-'
                ),
              ],
              ['Pay schedule', [p.pay?.pay_group, p.pay?.pay_frequency].filter(Boolean).join(', ') || 'Set up automatically'],
              ...(pf
                ? [
                    [
                      'Pension',
                      <span key="pn" className="flex flex-wrap items-center gap-2">
                        <span data-testid="pay-pension">{pensionSummary(pf)}</span>
                        {canSet ? (
                          <button type="button" data-testid="btn-edit-pension" className="min-h-11 font-bold text-royal underline" onClick={() => setPensionOpen(true)}>
                            Change
                          </button>
                        ) : null}
                      </span>,
                    ] as [string, ReactNode],
                  ]
                : []),
            ]}
          />
          {pf && (pf.lines ?? []).length > 0 ? (
            <div className="mt-4" data-testid="pay-lines">
              <Table caption="Pay components" minWidth={420}>
                <THead>
                  <tr>
                    <Th>Component</Th>
                    <Th className="text-right">Per month</Th>
                  </tr>
                </THead>
                <TBody>
                  {(pf.lines ?? []).map((l) => (
                    <Tr key={l.component} data-testid="pay-line-row">
                      <Td>
                        {l.name}
                        {l.kind === 'deduction' ? <span className="ml-2 text-xs text-muted">deduction</span> : null}
                        {l.status === 'archived' ? <span className="ml-2 text-xs text-bad">no longer paid</span> : null}
                      </Td>
                      <Td className="text-right font-mono" data-testid={`pay-line-${l.code}`}>
                        {l.kind === 'deduction' ? '-' : ''}
                        {formatMoney(l.computed_minor ?? 0, cur)}
                      </Td>
                    </Tr>
                  ))}
                </TBody>
              </Table>
              <p className="mt-2 text-[13px] text-muted">Tax and pension are worked out by the country rules at each payroll run.</p>
            </div>
          ) : pf ? (
            <p className="mt-3 text-[13px] text-muted" data-testid="pay-one-amount">
              This pay is one amount. Use Edit pay to break it into basic, allowances and deductions.
            </p>
          ) : null}
          {differs ? (
            <p className="mt-3 text-[13px] text-muted" data-testid="pay-differs">
              The pay structure for this level and department is {formatMoney(suggested ?? 0, cur)}.
            </p>
          ) : null}
          {pf === null && suggested === null ? (
            <p className="mt-3 text-[13px] text-muted" data-testid="pay-hint">
              {resolved.data?.reason === 'no_level'
                ? 'Set a level on the Job tab to fill pay from a pay structure, or enter it by hand.'
                : 'No pay structure matches this level and department. Enter the pay by hand or add a pay structure under Payroll.'}
            </p>
          ) : null}
        </>
      )}
      {pf && canSet ? <PensionDialog employeeId={p.id} profile={pf} open={pensionOpen} onClose={() => setPensionOpen(false)} /> : null}
      <SetPayDialog employeeId={p.id} entityId={pf?.entity_id ?? p.entity_id} currency={cur} profile={pf} suggestion={resolved.data} open={open} onClose={() => setOpen(false)} />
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
  const canWrite = usePerm('people:write');
  const [dlg, setDlg] = useState<'bank' | 'tax' | null>(null);
  const pay = p.pay;
  const cur = pay?.currency ?? 'NGN';
  const hasBank = Boolean(pay?.bank_name);
  const hold = pay?.bank_on_hold === true;
  if (!pay)
    return (
      <EmptyState
        icon="lock"
        title="No pay record"
        description="Pay and bank details need payroll access."
      />
    );
  return (
    <div className="flex flex-col gap-5">
      {canWrite ? null : <ReadOnlyNote need="people:write" />}
      <Panel
        title="Bank account"
        description="Restricted. Every view is logged with your name."
        actions={
          canWrite ? (
            <Act icon={hasBank ? 'edit' : 'plus'} variant={hasBank ? 'outline' : 'primary'} testId="btn-edit-bank" onClick={() => setDlg('bank')}>
              {hasBank ? 'Change bank details' : 'Add bank details'}
            </Act>
          ) : null
        }
      >
        {hasBank ? (
          <>
            <Dl
              rows={[
                ['Bank', pay.bank_name],
                ['Account name', pay.account_name],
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
                ['Currency', cur],
              ]}
            />
            {hold ? (
              <p data-testid="bank-hold" className="mt-4 rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn">
                Change pending until {dateOrDash(pay.bank_effective_from)}. Until then payroll pays the previous account, or nobody when there was none.
              </p>
            ) : null}
          </>
        ) : (
          <EmptyState
            icon="card"
            title="No bank account"
            description="Add the account salary is paid into. It is held for 3 working days before a pay run can use it."
            action={canWrite ? <Act variant="primary" icon="plus" testId="btn-add-bank" onClick={() => setDlg('bank')}>Add bank details</Act> : undefined}
          />
        )}
        <p className="mt-4 text-xs text-muted">
          Bank changes wait 3 working days before they reach a pay run, and the account name is checked against the employee first.
        </p>
      </Panel>

      <Panel
        title="Tax and pension"
        actions={canWrite ? <Act icon="edit" testId="btn-edit-tax" onClick={() => setDlg('tax')}>{pay.tax_id_masked || pay.pension_pin_masked ? 'Edit tax ID and pension PIN' : 'Add tax ID and pension PIN'}</Act> : null}
      >
        <Dl
          rows={[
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
      </Panel>

      <PayPanel p={p} currency={cur} />

      <Panel title="Bank history" description="Earlier accounts are kept. Numbers are always masked.">
        {pay.bank_history.length === 0 ? (
          <p className="text-sm text-muted" data-testid="bank-history-empty">No bank changes yet.</p>
        ) : (
          <Table caption="Bank history" minWidth={480}>
            <THead>
              <Tr>
                <Th>Bank</Th>
                <Th>Account</Th>
                <Th>From</Th>
                <Th>Status</Th>
              </Tr>
            </THead>
            <TBody>
              {pay.bank_history.map((h, i) => (
                <Tr key={i} data-testid="row-bank-history">
                  <Td className="font-bold">{h.bank_name}</Td>
                  <Td className="font-mono">{h.account_number_masked}</Td>
                  <Td>{h.from ? formatDate(h.from) : '-'}</Td>
                  <Td><Chip kind={h.status === 'active' ? 'good' : 'neutral'}>{h.status === 'active' ? 'Current' : 'Replaced'}</Chip></Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
      </Panel>
      <BankDialog person={p} open={dlg === 'bank'} onClose={() => setDlg(null)} />
      <TaxPensionDialog person={p} open={dlg === 'tax'} onClose={() => setDlg(null)} />
    </div>
  );
}

const docKind = (s?: string | null): ChipKind =>
  /verif|signed|ok|valid/i.test(s ?? '')
    ? 'good'
    : /reject|expire/i.test(s ?? '')
      ? 'bad'
      : /pending|missing/i.test(s ?? '')
        ? 'warn'
        : 'neutral';

export function DocumentsTab({ p }: { p: PersonDetail }) {
  const canWrite = usePerm('people:write');
  const toast = useToast();
  const act = useDocumentAction(p.id);
  const download = useDownloadPersonDocument(p.id);
  const [add, setAdd] = useState(false);
  const [reject, setReject] = useState<{ id: string; name: string } | null>(null);
  const [del, setDel] = useState<{ id: string; name: string } | null>(null);
  const [delError, setDelError] = useState<string | null>(null);
  const run = (v: Parameters<typeof act.mutate>[0], ok: string) =>
    act.mutate(v, { onSuccess: () => toast.success(ok), onError: (e) => toast.error('Could not update the document', errorMessage(e)) });
  return (
    <>
      <Panel
        title="Documents"
        actions={canWrite ? <Act variant="primary" icon="upload" testId="btn-add-document" onClick={() => setAdd(true)}>Add document</Act> : null}
      >
        {canWrite ? null : <ReadOnlyNote need="people:write" />}
        {p.documents.length === 0 ? (
          <EmptyState
            icon="doc"
            title="No documents"
            description="Contracts and IDs appear here once uploaded."
            action={canWrite ? <Act variant="primary" icon="upload" testId="btn-add-document-empty" onClick={() => setAdd(true)}>Add document</Act> : undefined}
          />
        ) : (
          <Table caption="Documents" minWidth={640}>
            <THead>
              <Tr>
                <Th>Document</Th>
                <Th>Type</Th>
                <Th>Status</Th>
                <Th>Expires</Th>
                <Th>Actions</Th>
              </Tr>
            </THead>
            <TBody>
              {p.documents.map((d) => (
                <Tr key={d.id} data-testid="row-document">
                  <Td className="font-bold">{d.name}</Td>
                  <Td className="capitalize">{(d.type ?? '-').replace(/_/g, ' ')}</Td>
                  <Td>
                    {d.status ? <Chip kind={docKind(d.status)}>{d.status}</Chip> : '-'}
                    {d.reason ? <span className="mt-1 block text-xs text-muted">{d.reason}</span> : null}
                  </Td>
                  <Td>{dateOrDash(d.expires_at)}</Td>
                  <Td>
                    <span className="flex flex-wrap gap-1.5">
                      <RowAct testId="btn-download-document" label={`Download ${d.name}`} onClick={() => download.mutate({ docId: d.id, filename: d.name }, { onError: (e) => toast.error('Could not download', errorMessage(e)) })} />
                      {canWrite && d.verification === 'pending' ? (
                        <>
                          <RowAct testId="btn-verify-document" label={`Verify ${d.name}`} disabled={act.isPending} onClick={() => run({ docId: d.id, action: 'verify' }, 'Document verified')} />
                          <RowAct testId="btn-reject-document" label={`Reject ${d.name}`} onClick={() => setReject({ id: d.id, name: d.name })} />
                        </>
                      ) : null}
                      {canWrite ? <RowAct danger testId="btn-delete-document" label={`Delete ${d.name}`} onClick={() => { setDelError(null); setDel({ id: d.id, name: d.name }); }} /> : null}
                    </span>
                  </Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
      </Panel>
      <DocumentDialog person={p} open={add} onClose={() => setAdd(false)} />
      <RejectDocumentDialog person={p} doc={reject} onClose={() => setReject(null)} />
      <ConfirmDialog
        open={del !== null}
        onClose={() => setDel(null)}
        title="Delete document"
        description={del ? `Delete ${del.name}? The employee loses access to it and it leaves this list. The deletion is audited.` : undefined}
        confirmLabel="Delete"
        danger
        loading={act.isPending}
        onConfirm={() => {
          if (!del) return;
          act.mutate(
            { docId: del.id, action: 'delete' },
            {
              onSuccess: () => {
                toast.success('Document deleted');
                setDel(null);
              },
              onError: (e) => setDelError(errorMessage(e)),
            },
          );
        }}
      >
        {delError ? <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">{delError}</p> : null}
      </ConfirmDialog>
    </>
  );
}

export function TimeOffTab({ p }: { p: PersonDetail }) {
  const canAdjust = usePerm('timeoff:manage');
  const [open, setOpen] = useState(false);
  const t = p.time_off;
  const empty = !t || (t.balances.length === 0 && t.requests.length === 0);
  const adjustBtn = (id: string) =>
    canAdjust ? (
      <Act variant={empty ? 'primary' : 'outline'} icon="plus" testId={id} onClick={() => setOpen(true)}>Adjust balance</Act>
    ) : null;
  return (
    <div className="flex flex-col gap-5">
      {canAdjust ? null : <ReadOnlyNote need="timeoff:manage" />}
      {empty ? (
        <Panel title="Time off" actions={adjustBtn('btn-adjust-leave')}>
          <EmptyState icon="cal" title="No leave activity" description="Balances appear once a leave policy applies to this person, or add days by hand." action={adjustBtn('btn-adjust-leave-empty') ?? undefined} />
        </Panel>
      ) : (
        <>
          <Panel title="Balances" actions={adjustBtn('btn-adjust-leave')}>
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
        </>
      )}
      <AdjustLeaveDialog person={p} open={open} onClose={() => setOpen(false)} />
    </div>
  );
}

export function DevicesTab({ p }: { p: PersonDetail }) {
  const canAssign = usePerm('assets:manage');
  const [open, setOpen] = useState(false);
  const btn = (id: string) =>
    canAssign ? <Act variant={p.devices.length ? 'outline' : 'primary'} icon="plus" testId={id} onClick={() => setOpen(true)}>Assign device</Act> : null;
  return (
    <div className="flex flex-col gap-5">
      {canAssign ? null : <ReadOnlyNote need="assets:manage" />}
      <Panel title="Devices" actions={btn('btn-assign-device')}>
        {p.devices.length === 0 ? (
          <EmptyState icon="laptop" title="No devices assigned" description="Hand over a laptop or phone from stock." action={btn('btn-assign-device-empty') ?? undefined} />
        ) : (
          <ul className="divide-y divide-soft">
            {p.devices.map((d) => (
              <li key={d.id} className="flex items-center gap-3 py-3 text-sm">
                <div className="flex-1">
                  <p className="font-bold">{d.name}</p>
                  <p className="text-xs text-muted">
                    {d.tag ? `${d.tag} · ` : ''}Issued {dateOrDash(d.issued_at)}
                  </p>
                </div>
                {d.status ? (
                  <Chip kind={/ack/i.test(d.status) && !/pending/i.test(d.status) ? 'good' : 'warn'}>{d.status}</Chip>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </Panel>
      <AssignDeviceDialog person={p} open={open} onClose={() => setOpen(false)} />
    </div>
  );
}

export function LearningTab({ p }: { p: PersonDetail }) {
  const canAssign = usePerm('learning:manage');
  const [open, setOpen] = useState(false);
  const l = p.learning;
  const empty = !l || (l.total === 0 && l.items.length === 0);
  const btn = (id: string) =>
    canAssign ? <Act variant={empty ? 'primary' : 'outline'} icon="plus" testId={id} onClick={() => setOpen(true)}>Assign course</Act> : null;
  return (
    <div className="flex flex-col gap-5">
      {canAssign ? null : <ReadOnlyNote need="learning:manage" />}
      {empty ? (
        <Panel title="Learning" actions={btn('btn-assign-course')}>
          <EmptyState icon="book" title="No courses assigned" description="Assign a course and it appears in their learning list." action={btn('btn-assign-course-empty') ?? undefined} />
        </Panel>
      ) : (
        <Panel title="Mandatory courses" description={`${l.done} of ${l.total} done${l.next_due ? ` · Next due ${l.next_due}` : ''}`} actions={btn('btn-assign-course')}>
          <Progress value={l.done} max={l.total || 1} label="Mandatory courses completed" />
          <ul className="mt-4 divide-y divide-soft">
            {l.items.map((i) => (
              <li key={i.title} className="flex items-center gap-3 py-2.5 text-sm">
                <span className="flex-1 font-bold">{i.title}</span>
                {i.due ? <span className="text-muted">Due {dateOrDash(i.due)}</span> : null}
                <Chip kind={/done|complete/i.test(i.status ?? '') ? 'good' : 'warn'}>{i.status ?? 'Assigned'}</Chip>
              </li>
            ))}
          </ul>
        </Panel>
      )}
      <AssignCourseDialog person={p} open={open} onClose={() => setOpen(false)} />
    </div>
  );
}

export function PerformanceTab({ p }: { p: PersonDetail }) {
  const f = p.performance;
  const link = (
    <Can permission="performance:manage">
      <ButtonLink href="/admin/performance" variant="outline" icon="external" className="min-h-11" data-testid="link-performance">
        Open performance cycles
      </ButtonLink>
    </Can>
  );
  return (
    <div className="flex flex-col gap-5">
      <p data-testid="readonly-reason" className="rounded-ctl bg-tint px-3 py-2 text-[13px] text-muted">
        Ratings and goals are entered during a review cycle in the Performance module, so they cannot be edited here.
      </p>
      {!f ? (
        <Panel title="Performance" actions={link}>
          <EmptyState icon="star" title="No performance data yet" description="Reviews appear here after a cycle includes this person." />
        </Panel>
      ) : (
        <Panel title="Performance" description={f.cycle ?? undefined} actions={link}>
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
      )}
    </div>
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
  const canWrite = usePerm('people:write');
  const canSettings = usePerm('settings');
  const invite = useInvitePerson(p.id);
  const setStatus = useSetLoginStatus(p.id);
  const [link, setLink] = useState<string | null>(null);
  const [roles, setRoles] = useState(false);
  const [confirm, setConfirm] = useState<'revoke' | 'restore' | null>(null);
  const [statusError, setStatusError] = useState<string | null>(null);
  const login = p.login ?? { status: 'none' as const };
  const user = useLoginUser(login.user_id, login.email, canSettings && login.status !== 'none');
  const chip = LOGIN[login.status] ?? LOGIN.none!;
  const left = p.status === 'terminated';
  const canInvite = login.status === 'none' || login.status === 'invited';
  const generate = async () => {
    try {
      const r = await invite.mutateAsync();
      setLink(r.invite_link ?? null);
      if (r.invite_link) {
        toast.success('Invite link ready', 'Copy it and send it to the person. Any earlier link no longer works.');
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
  const status = confirm === 'revoke' ? 'disabled' : 'active';
  return (
    <div data-testid="panel-signin">
      <Panel
        title="Sign-in"
        actions={
          canWrite ? (
            <>
              {canInvite ? (
                <Act
                  variant={login.status === 'none' ? 'primary' : 'outline'}
                  icon="mail"
                  testId="btn-generate-invite"
                  reason={left ? 'This person has left, so they cannot be invited.' : undefined}
                  onClick={generate}
                >
                  {login.status === 'none' ? 'Create login and invite link' : 'Resend invite'}
                </Act>
              ) : null}
              {canSettings && (login.status === 'active' || login.status === 'invited') && login.user_id ? (
                <Act variant="danger" icon="lock" testId="btn-revoke-login" onClick={() => { setStatusError(null); setConfirm('revoke'); }}>Revoke login</Act>
              ) : null}
              {canSettings && login.status === 'disabled' && login.user_id && !left ? (
                <Act icon="refresh" testId="btn-restore-login" onClick={() => { setStatusError(null); setConfirm('restore'); }}>Restore login</Act>
              ) : null}
              {canSettings && login.user_id && login.status !== 'none' ? (
                <Act icon="shield" testId="btn-edit-roles" onClick={() => setRoles(true)}>Edit roles</Act>
              ) : null}
            </>
          ) : null
        }
      >
        {canWrite ? null : <ReadOnlyNote need="people:write" />}
        {canWrite && !canSettings && login.status !== 'none' ? (
          <Reason>Revoking a login and changing roles needs the settings permission.</Reason>
        ) : null}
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
            <span className="text-xs text-muted">Access was revoked. {canSettings ? 'Restore it here when the person returns.' : 'Ask an administrator with the settings permission to restore it.'}</span>
          ) : null}
        </div>
        {user.data ? (
          <p className="mt-4 flex flex-wrap items-center gap-2 text-sm" data-testid="login-roles">
            <span className="text-xs font-bold text-muted">Roles</span>
            {user.data.roles.length ? user.data.roles.map((r) => <Chip key={r} kind="neutral">{r.replace(/_/g, ' ')}</Chip>) : <span className="text-muted">None</span>}
          </p>
        ) : null}
        {link ? (
          <div className="mt-4 flex flex-col gap-2 sm:flex-row sm:items-center" data-testid="invite-link-block">
            <input
              readOnly
              value={link}
              aria-label="Invite link"
              data-testid="invite-link"
              className="min-w-0 flex-1 rounded-ctl border border-line bg-white px-3 py-2 font-mono text-xs"
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button size="md" className="min-h-11" onClick={copy} data-testid="btn-copy-invite">
              Copy link
            </Button>
          </div>
        ) : null}
      </Panel>
      <ConfirmDialog
        open={confirm !== null}
        onClose={() => setConfirm(null)}
        title={confirm === 'revoke' ? 'Revoke login' : 'Restore login'}
        description={
          confirm === 'revoke'
            ? 'They are signed out everywhere and cannot sign in until the login is restored. Their employee record is not changed.'
            : 'They can sign in again with their existing password, or with a new invite link.'
        }
        confirmLabel={confirm === 'revoke' ? 'Revoke login' : 'Restore login'}
        danger={confirm === 'revoke'}
        loading={setStatus.isPending}
        onConfirm={() => {
          if (!login.user_id) return;
          setStatus.mutate(
            { userId: login.user_id, status },
            {
              onSuccess: () => {
                toast.success(confirm === 'revoke' ? 'Login revoked' : 'Login restored');
                setConfirm(null);
              },
              onError: (e) => setStatusError(errorMessage(e)),
            },
          );
        }}
      >
        {statusError ? <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">{statusError}</p> : null}
      </ConfirmDialog>
      {login.user_id ? <LoginRolesDialog person={p} userId={login.user_id} current={user.data?.roles ?? []} open={roles} onClose={() => setRoles(false)} /> : null}
    </div>
  );
}

export function AccessTab({ p }: { p: PersonDetail }) {
  return (
    <div className="flex flex-col gap-5">
      <SignInPanel p={p} />
      <Panel
        title="App accounts"
        description="Accounts are created by the joiner automation when the person is hired."
        actions={
          <Can permission="integrations:manage">
            <ButtonLink href="/admin/integrations" variant="outline" icon="external" className="min-h-11" data-testid="link-integrations">
              Manage in Integrations
            </ButtonLink>
          </Can>
        }
      >
        {p.access.length === 0 ? (
          <EmptyState icon="link" title="No app accounts" description="Nothing has been provisioned for this person yet." />
        ) : (
          <ul className="divide-y divide-soft">
            {p.access.map((a) => (
              <li key={a.provider} className="flex items-center gap-3 py-3 text-sm">
                <div className="flex-1">
                  <p className="font-bold">{a.name ?? a.provider}</p>
                  {a.detail ? <p className="text-xs text-muted">{a.detail}</p> : null}
                </div>
                <StatusChip
                  thing="app"
                  kind={/active|created|success/i.test(a.status ?? '') ? 'good' : /fail/i.test(a.status ?? '') ? 'bad' : 'warn'}
                  label={a.status ?? 'Pending'}
                />
              </li>
            ))}
          </ul>
        )}
      </Panel>
    </div>
  );
}

const KIND: Record<string, string> = {
  hired: 'Hired',
  job_change: 'Job change',
  promotion: 'Promotion',
  transfer: 'Transfer',
  manager_change: 'Manager change',
  status_change: 'Status',
  termination: 'Exit',
  profile: 'Profile',
  note: 'Note',
};

export function HistoryTab({ p }: { p: PersonDetail }) {
  const canWrite = usePerm('people:write');
  const toast = useToast();
  const cancel = useCancelScheduled(p.id);
  const [add, setAdd] = useState(false);
  const [cancelId, setCancelId] = useState<string | null>(null);
  const [cancelError, setCancelError] = useState<string | null>(null);
  const btn = (id: string) =>
    canWrite ? (
      <Act variant={p.history.length ? 'outline' : 'primary'} icon="plus" testId={id} onClick={() => setAdd(true)}>Add note</Act>
    ) : null;
  return (
    <>
      <Panel title="Employment history" description="Job changes and notes, newest first. Entries from promotions, transfers and edits are written automatically." actions={btn('btn-add-note')}>
        {canWrite ? null : <ReadOnlyNote need="people:write" />}
        {p.history.length === 0 ? (
          <EmptyState icon="clock" title="No history yet" description="Add a note to start the record." action={btn('btn-add-note-empty') ?? undefined} />
        ) : (
          <Table caption="Employment history" minWidth={560}>
            <THead>
              <Tr>
                <Th>Effective</Th>
                <Th>Type</Th>
                <Th>Change</Th>
                <Th>By</Th>
                {canWrite ? <Th>Actions</Th> : null}
              </Tr>
            </THead>
            <TBody>
              {p.history.map((h, i) => (
                <Tr key={h.id ?? i} data-testid="row-history">
                  <Td className="whitespace-nowrap">
                    {h.effective_at ? formatDate(h.effective_at) : h.at ? formatDateTime(h.at) : '-'}
                  </Td>
                  <Td>{h.kind ? <Chip kind={h.kind === 'note' ? 'info' : 'neutral'}>{KIND[h.kind] ?? h.kind}</Chip> : '-'}</Td>
                  <Td className="font-semibold">{h.change ?? h.description ?? h.action ?? h.field ?? '-'}</Td>
                  <Td>{h.by ?? h.actor ?? h.approved_by ?? 'System'}</Td>
                  {canWrite ? (
                    <Td>
                      {h.state === 'scheduled' && h.id ? (
                        <RowAct testId="btn-cancel-scheduled" label="Cancel scheduled change" onClick={() => { setCancelError(null); setCancelId(h.id ?? null); }} />
                      ) : null}
                    </Td>
                  ) : null}
                </Tr>
              ))}
            </TBody>
          </Table>
        )}
      </Panel>
      <HistoryNoteDialog person={p} open={add} onClose={() => setAdd(false)} />
      <ConfirmDialog
        open={cancelId !== null}
        onClose={() => setCancelId(null)}
        title="Cancel scheduled change"
        description="The change will not be applied. This is audited."
        confirmLabel="Cancel change"
        danger
        loading={cancel.isPending}
        onConfirm={() => {
          if (!cancelId) return;
          cancel.mutate(cancelId, {
            onSuccess: () => {
              toast.success('Scheduled change cancelled');
              setCancelId(null);
            },
            onError: (e) => setCancelError(errorMessage(e)),
          });
        }}
      >
        {cancelError ? <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">{cancelError}</p> : null}
      </ConfirmDialog>
    </>
  );
}
