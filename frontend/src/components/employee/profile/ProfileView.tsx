'use client';

import { useSearchParams } from 'next/navigation';
import { useState, type ReactNode } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Card, Panel } from '@/components/ui/Card';
import { Chip, type ChipKind } from '@/components/ui/Chip';
import { EmptyState, ErrorState } from '@/components/ui/EmptyState';
import { Icon } from '@/components/ui/Icon';
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useBank, useChangeRequests, useDocuments, useProfile } from '@/features/profile/hooks';
import { safeUrl } from '@/features/shared';
import { BioPanels } from './BioPanel';
import { BankChangeDialog, ProfileChangeDialog, UploadDocumentDialog } from './ProfileDialogs';
import { ProfileNav, isProfileTab, type ProfileTabKey } from './ProfileNav';

function Field({ label, children, testId }: { label: string; children: ReactNode; testId?: string }) {
  return (
    <div className="min-w-0 py-2.5">
      <dt className="text-xs font-semibold text-muted">{label}</dt>
      <dd data-testid={testId} className="mt-0.5 break-words text-sm font-semibold">
        {children || <span className="text-muted">Not provided</span>}
      </dd>
    </div>
  );
}

function Section({
  q,
  children,
  rows = 4,
}: {
  q: { isLoading: boolean; isError: boolean; error: unknown; refetch: () => unknown };
  children: ReactNode;
  rows?: number;
}) {
  if (q.isLoading) return <SkeletonRows rows={rows} />;
  if (q.isError)
    return (
      <ErrorState
        message={isApiError(q.error) ? q.error.message : errorMessage(q.error)}
        requestId={isApiError(q.error) ? q.error.requestId : undefined}
        onRetry={() => q.refetch()}
      />
    );
  return <>{children}</>;
}

const CR_KIND: Record<string, { label: string; kind: ChipKind }> = {
  pending: { label: 'Pending HR review', kind: 'warn' },
  approved: { label: 'Approved', kind: 'good' },
  rejected: { label: 'Rejected', kind: 'bad' },
};

function PendingChanges() {
  const q = useChangeRequests();
  const pending = (q.data ?? []).filter((c) => c.status === 'pending');
  if (pending.length === 0) return null;
  return (
    <Panel
      title="Waiting for HR"
      description="These changes apply once HR has checked them."
      headingLevel={3}
    >
      <ul data-testid="list-change-requests" className="divide-y divide-soft">
        {pending.map((c) => (
          <li
            key={c.id}
            data-testid="row-change-requests"
            className="flex flex-wrap items-center gap-3 py-2.5"
          >
            <span className="min-w-0 flex-1 text-sm">
              <span className="font-bold">{c.label}</span>
              {c.new_value ? (
                <span className="text-muted">{`: ${c.field === 'bank_account' ? '****' + c.new_value.slice(-4) : c.new_value}`}</span>
              ) : null}
            </span>
            <span data-testid="status-change-request">
              <Chip kind="warn">Pending HR review</Chip>
            </span>
          </li>
        ))}
      </ul>
    </Panel>
  );
}

function Overview() {
  const q = useProfile();
  const p = q.data;
  return (
    <div className="grid items-start gap-5 lg:grid-cols-2">
      <div className="space-y-5">
        <Panel
          title="My details"
          description="Changes to name, bank or ID go to HR for checking before they apply."
        >
          <Section q={q}>
            {p ? (
              <dl className="grid grid-cols-1 gap-x-6 sm:grid-cols-2">
                <Field label="Legal name">{p.legal_name}</Field>
                <Field label="Date of birth">{p.date_of_birth ? formatDate(p.date_of_birth) : ''}</Field>
                <Field label="Work email">{p.email}</Field>
                <Field label="Phone" testId="profile-phone">
                  {p.phone}
                </Field>
                <Field label="Home address" testId="profile-address">
                  {p.address}
                </Field>
                <Field label="Emergency contact" testId="profile-emergency-contact">
                  {[p.emergency_contact_name, p.emergency_contact_relationship, p.emergency_contact_phone]
                    .filter(Boolean)
                    .join(', ')}
                </Field>
              </dl>
            ) : null}
          </Section>
        </Panel>
        {p ? <BioPanels profile={p} /> : null}
        <PendingChanges />
      </div>
      <JobPanel />
    </div>
  );
}

function JobPanel() {
  const q = useProfile();
  const p = q.data;
  return (
    <Panel title="My job" description="Managed by HR. Ask for a change through your manager.">
      <Section q={q}>
        {p ? (
          <dl data-testid="profile-job" className="grid grid-cols-1 gap-x-6 sm:grid-cols-2">
            <Field label="Job title">{p.title}</Field>
            <Field label="Department">{p.department_path ?? p.department}</Field>
            <Field label="Entity">{p.entity}</Field>
            <Field label="Location">{[p.location, p.country].filter(Boolean).join(', ')}</Field>
            <Field label="Manager">{p.manager_name}</Field>
            <Field label="Grade">{p.grade}</Field>
            <Field label="Employment type">{p.employment_type}</Field>
            <Field label="Start date">{p.start_date ? formatDate(p.start_date) : ''}</Field>
            <Field label="Probation ends">{p.probation_ends ? formatDate(p.probation_ends) : ''}</Field>
          </dl>
        ) : null}
      </Section>
    </Panel>
  );
}

function Documents() {
  const q = useDocuments();
  const [upload, setUpload] = useState(false);
  const docs = q.data ?? [];
  return (
    <Panel
      title="My documents"
      actions={
        <Button icon="upload" size="sm" onClick={() => setUpload(true)} data-testid="btn-upload-document">
          Upload
        </Button>
      }
      padded
    >
      <Section q={q} rows={3}>
        {docs.length === 0 ? (
          <EmptyState
            icon="doc"
            title="No documents yet"
            description="Upload your ID or certificates so HR can verify them."
            className="py-8"
          />
        ) : (
          <ul data-testid="list-documents" className="divide-y divide-soft">
            {docs.map((d) => {
              const url = safeUrl(d.download_url);
              return (
                <li key={d.id} data-testid="row-documents" className="flex flex-wrap items-center gap-3 py-3">
                  <Icon name="doc" className="flex-none text-royal" />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-bold">{d.name}</p>
                    <p className="text-xs text-muted">
                      {[d.type, d.expires_at ? `Expires ${formatDate(d.expires_at)}` : null]
                        .filter(Boolean)
                        .join(' · ')}
                    </p>
                  </div>
                  {d.status ? (
                    <Chip
                      kind={
                        /verified|signed|approved/i.test(d.status)
                          ? 'good'
                          : /expir|reject/i.test(d.status)
                            ? 'warn'
                            : 'neutral'
                      }
                    >
                      {d.status}
                    </Chip>
                  ) : null}
                  {url ? (
                    <a
                      href={url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="text-[13px] font-bold text-royal hover:underline"
                      aria-label={`Open ${d.name}`}
                    >
                      Open
                    </a>
                  ) : null}
                </li>
              );
            })}
          </ul>
        )}
      </Section>
      <UploadDocumentDialog open={upload} onClose={() => setUpload(false)} />
    </Panel>
  );
}

function BankPanel() {
  const q = useBank();
  const [open, setOpen] = useState(false);
  const b = q.data;
  return (
    <Panel
      title="Bank account"
      description="Where your salary is paid. Only the last four digits are shown."
      actions={
        <Button size="sm" variant="outline" onClick={() => setOpen(true)} data-testid="btn-change-bank">
          Request a change
        </Button>
      }
    >
      <Section q={q} rows={2}>
        {b ? (
          <dl className="grid grid-cols-1 gap-x-6 sm:grid-cols-3">
            <Field label="Bank">{b.bank_name}</Field>
            <Field label="Account name">{b.account_name}</Field>
            <Field label="Account number" testId="bank-account">
              {b.masked}
            </Field>
            {b.on_hold ? (
              <p
                data-testid="bank-pending"
                role="status"
                className="mt-3 rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn sm:col-span-3"
              >
                Change pending until {b.effective_from ? formatDate(b.effective_from) : 'it takes effect'}. Until
                then your salary is paid into your previous account, if you had one.
              </p>
            ) : null}
          </dl>
        ) : (
          <EmptyState
            icon="card"
            title="No bank account on file"
            description="Add one so payroll can pay you."
            className="py-8"
          />
        )}
      </Section>
      <BankChangeDialog open={open} onClose={() => setOpen(false)} />
    </Panel>
  );
}

function Requests() {
  const q = useChangeRequests();
  const rows = q.data ?? [];
  return (
    <Panel title="My change requests" description="HR checks changes to your details before they apply.">
      <Section q={q} rows={3}>
        {rows.length === 0 ? (
          <EmptyState
            icon="check"
            title="No change requests"
            description="Use Edit details to ask for a change."
            className="py-8"
          />
        ) : (
          <ul data-testid="list-change-requests-all" className="divide-y divide-soft">
            {rows.map((c) => {
              const s = CR_KIND[c.status] ?? { label: c.status, kind: 'neutral' as ChipKind };
              return (
                <li key={c.id} className="flex flex-wrap items-center gap-3 py-3">
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-bold">{c.label}</p>
                    <p className="text-xs text-muted">
                      {[
                        c.field === 'bank_account' ? null : c.new_value,
                        c.created_at ? `Sent ${formatDate(c.created_at)}` : null,
                        c.reason ? `Reason: ${c.reason}` : null,
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </p>
                  </div>
                  <span data-testid={c.status === 'pending' ? 'status-change-request' : undefined}>
                    <Chip kind={s.kind}>{s.label}</Chip>
                  </span>
                </li>
              );
            })}
          </ul>
        )}
      </Section>
    </Panel>
  );
}

export function ProfileView() {
  const params = useSearchParams();
  const t = params.get('tab');
  const tab: ProfileTabKey = isProfileTab(t) ? t : 'overview';
  const q = useProfile();
  const p = q.data;
  const [edit, setEdit] = useState(false);

  return (
    <div data-testid="page-profile" className="space-y-5">
      <Card>
        {q.isLoading ? (
          <div className="flex items-center gap-4" role="status" aria-label="Loading profile">
            <Skeleton className="h-[72px] w-[72px] rounded-full" />
            <div className="flex-1 space-y-2">
              <Skeleton className="h-6 w-1/3" />
              <Skeleton className="h-4 w-1/2" />
            </div>
          </div>
        ) : q.isError ? (
          <ErrorState
            message={isApiError(q.error) ? q.error.message : errorMessage(q.error)}
            requestId={isApiError(q.error) ? q.error.requestId : undefined}
            onRetry={() => q.refetch()}
          />
        ) : p ? (
          <div className="flex flex-wrap items-center gap-4">
            <Avatar name={p.name} src={p.avatar_url} size={72} />
            <div className="min-w-0 flex-1">
              <h1 className="text-2xl font-extrabold tracking-tight">{p.name}</h1>
              <p className="text-sm text-muted">
                {[p.title, p.department_path ?? p.department, p.manager_name ? `Reports to ${p.manager_name}` : null]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
              <div className="mt-2 flex flex-wrap gap-1.5">
                {p.entity ? <Chip kind="info">{p.entity}</Chip> : null}
                {p.location ? <Chip kind="neutral">{p.location}</Chip> : null}
                {p.employee_number ? <Chip kind="neutral">{p.employee_number}</Chip> : null}
              </div>
            </div>
            <Button icon="edit" data-testid="btn-edit-profile" onClick={() => setEdit(true)} disabled={!p}>
              Edit details
            </Button>
          </div>
        ) : (
          <h1 className="text-2xl font-extrabold">My profile</h1>
        )}
      </Card>

      <ProfileNav active={tab} />

      <div role="region" aria-label={tab} data-testid={`panel-${tab}`}>
        {tab === 'overview' ? <Overview /> : null}
        {tab === 'job' ? <JobPanel /> : null}
        {tab === 'documents' ? <Documents /> : null}
        {tab === 'bank' ? <BankPanel /> : null}
        {tab === 'requests' ? <Requests /> : null}
      </div>

      <ProfileChangeDialog open={edit} onClose={() => setEdit(false)} profile={p} />
    </div>
  );
}
