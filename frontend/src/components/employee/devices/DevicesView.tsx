'use client';

import { useEffect, useState } from 'react';
import {
  Button,
  Card,
  Chip,
  EmptyState,
  Icon,
  PageHeader,
  Select,
  Textarea,
  useToast,
} from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { ConfirmDialog, FormDialog } from '@/components/employee/selfservice/Dialogs';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useAcknowledgeDevice, useDevices, useReportIssue } from '@/features/devices/hooks';
import { ISSUE_KINDS, issueFormSchema, type Device, type IssueForm } from '@/features/devices/schemas';

const daysSince = (iso: string | null): number | null =>
  iso ? Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 86_400_000)) : null;

export function DevicesView() {
  const q = useDevices();
  const toast = useToast();
  const ack = useAcknowledgeDevice();
  const [ackTarget, setAckTarget] = useState<Device | null>(null);
  const [issueTarget, setIssueTarget] = useState<Device | null>(null);

  return (
    <div data-testid="page-devices" className="space-y-5">
      <PageHeader title="My devices" description="Equipment issued to you." />
      <Async query={q} rows={3}>
        {(rows) => {
          const waiting = rows.filter((d) => !d.acknowledged);
          return (
            <>
              {waiting.length > 0 ? (
                <div
                  role="status"
                  className="flex items-start gap-3 rounded-card border border-[#F2D88A] bg-warn-bg p-4 text-warn"
                >
                  <Icon name="alert" className="mt-0.5 flex-none" />
                  <p className="text-sm font-semibold">
                    Accept {waiting.map((d) => d.tag).join(', ')} and its terms.
                    {daysSince(waiting[0]?.issuedAt ?? null) !== null
                      ? ` ${daysSince(waiting[0]?.issuedAt ?? null)} days since it was issued.`
                      : ''}
                  </p>
                </div>
              ) : null}
              {rows.length === 0 ? (
                <Card>
                  <EmptyState
                    icon="laptop"
                    title="No devices assigned"
                    description="When IT issues you equipment it shows up here for you to accept."
                  />
                </Card>
              ) : (
                <ul data-testid="list-devices" className="grid gap-4 md:grid-cols-2">
                  {rows.map((d) => (
                    <li
                      key={d.id}
                      data-testid="row-devices"
                      className="rounded-card border border-line bg-white p-5 shadow-card"
                    >
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                          <h2 className="break-words text-base font-extrabold">{d.name}</h2>
                          <p className="text-[13px] text-muted">
                            {d.tag}
                            {d.issuedAt ? ` · Issued ${formatDate(d.issuedAt)}` : ''}
                            {d.condition ? `, condition ${d.condition}` : ''}
                          </p>
                        </div>
                        <span data-testid="status-device">
                          <Chip kind={d.acknowledged ? 'good' : 'warn'}>
                            {d.acknowledged ? 'Acknowledged' : 'Awaiting acknowledgement'}
                          </Chip>
                        </span>
                      </div>
                      <div className="mt-4 flex flex-wrap gap-2">
                        {!d.acknowledged ? (
                          <Button size="sm" data-testid="btn-acknowledge" onClick={() => setAckTarget(d)}>
                            Accept device
                          </Button>
                        ) : null}
                        <Button
                          size="sm"
                          variant="outline"
                          data-testid="btn-report-issue"
                          onClick={() => setIssueTarget(d)}
                        >
                          Report a problem
                        </Button>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
              <Card>
                <h2 className="text-[15px] font-extrabold">Your responsibilities</h2>
                <p className="mt-1 text-sm text-muted">
                  Keep devices encrypted and locked. Report loss within 24 hours. Return everything on your
                  last day.
                </p>
              </Card>
              <ConfirmDialog
                open={ackTarget !== null}
                title="Accept this device?"
                message={
                  ackTarget
                    ? `You confirm you received ${ackTarget.name} (${ackTarget.tag}) and agree to the device policy.`
                    : ''
                }
                confirmLabel="Accept device"
                loading={ack.isPending}
                onClose={() => setAckTarget(null)}
                onConfirm={() => {
                  if (!ackTarget) return;
                  ack.mutate(ackTarget.id, {
                    onSuccess: () => {
                      toast.success('Device accepted');
                      setAckTarget(null);
                    },
                    onError: (e) => toast.error('Could not accept', errorMessage(e)),
                  });
                }}
              />
              <IssueDialog device={issueTarget} onClose={() => setIssueTarget(null)} />
            </>
          );
        }}
      </Async>
    </div>
  );
}

function IssueDialog({ device, onClose }: { device: Device | null; onClose: () => void }) {
  const toast = useToast();
  const report = useReportIssue();
  const [kind, setKind] = useState<IssueForm['kind']>('fault');
  const [description, setDescription] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (device) {
      setKind('fault');
      setDescription('');
      setErrors({});
      setFormError(null);
    }
  }, [device]);
  return (
    <FormDialog
      name="device-issue"
      open={device !== null}
      title="Report a problem"
      description={device ? `${device.name} (${device.tag})` : undefined}
      onClose={onClose}
      submitLabel="Send to IT"
      loading={report.isPending}
      error={formError}
      onSubmit={() => {
        if (!device) return;
        const p = issueFormSchema.safeParse({ kind, description });
        if (!p.success) {
          const out: Record<string, string> = {};
          for (const i of p.error.issues) out[String(i.path[0])] ??= i.message;
          setErrors(out);
          return;
        }
        setErrors({});
        report.mutate(
          { id: device.id, form: p.data },
          {
            onSuccess: () => {
              toast.success('Sent to IT', 'They will contact you shortly.');
              onClose();
            },
            onError: (e) => {
              if (isApiError(e)) setErrors(e.fieldErrors);
              setFormError(errorMessage(e));
            },
          },
        );
      }}
    >
      <SField name="kind" label="What happened" error={errors.kind}>
        <Select
          data-testid="field-kind"
          value={kind}
          onChange={(e) => setKind(e.target.value as IssueForm['kind'])}
          {...errProps('kind', errors.kind)}
        >
          {ISSUE_KINDS.map((k) => (
            <option key={k.value} value={k.value}>
              {k.label}
            </option>
          ))}
        </Select>
      </SField>
      <SField name="description" label="Details" error={errors.description} required>
        <Textarea
          data-testid="field-description"
          rows={4}
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          {...errProps('description', errors.description)}
        />
      </SField>
    </FormDialog>
  );
}
