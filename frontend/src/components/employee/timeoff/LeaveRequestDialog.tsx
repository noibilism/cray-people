'use client';

import { useEffect, useMemo, useState } from 'react';
import { Input, Select, Textarea } from '@/components/ui';
import { useToast } from '@/components/ui';
import { FormDialog } from '@/components/employee/selfservice/Dialogs';
import { FileInput } from '@/components/employee/selfservice/FileInput';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { fileTypeOk, todayLagos, workingDays } from '@/features/selfservice/common';
import { isApiError, errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useCreateLeave, useHolidays } from '@/features/timeoff/hooks';
import { leaveFormSchema, type LeaveBalance } from '@/features/timeoff/schemas';

const ATTACH_TYPES = ['application/pdf', 'image/jpeg', 'image/png', 'image/webp'];
const ATTACH_EXT = ['.pdf', '.jpg', '.jpeg', '.png', '.webp'];
const MAX_BYTES = 5 * 1024 * 1024;

export function LeaveRequestDialog({
  open,
  onClose,
  balances,
  approver,
}: {
  open: boolean;
  onClose: () => void;
  balances: LeaveBalance[];
  approver?: string | null;
}) {
  const toast = useToast();
  const create = useCreateLeave();
  const [type, setType] = useState('');
  const [start, setStart] = useState('');
  const [end, setEnd] = useState('');
  const [half, setHalf] = useState<'none' | 'am' | 'pm'>('none');
  const [reason, setReason] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setType(balances[0]?.type ?? '');
    setStart('');
    setEnd('');
    setHalf('none');
    setReason('');
    setFile(null);
    setErrors({});
    setFormError(null);
  }, [open, balances]);

  const year = Number((start || todayLagos()).slice(0, 4));
  const holidays = useHolidays(year);
  const holidaySet = useMemo(() => new Set((holidays.data ?? []).map((h) => h.date)), [holidays.data]);
  const bal = balances.find((b) => b.type === type);
  const days = half !== 'none' && start && start === end ? 0.5 : workingDays(start, end, holidaySet);
  const after = bal ? bal.remaining - days : null;

  const pickFile = (f: File | null) => {
    if (!f) return setFile(null);
    if (!fileTypeOk(f, ATTACH_TYPES, ATTACH_EXT)) {
      setErrors((e) => ({ ...e, attachment: 'Attach a PDF, JPG, PNG or WebP file.' }));
      return setFile(null);
    }
    if (f.size > MAX_BYTES) {
      setErrors((e) => ({ ...e, attachment: 'That file is over 5 MB.' }));
      return setFile(null);
    }
    setErrors((e) => Object.fromEntries(Object.entries(e).filter(([k]) => k !== 'attachment')));
    setFile(f);
  };

  const submit = () => {
    setFormError(null);
    const parsed = leaveFormSchema.safeParse({ type, start, end, half_day: half, reason });
    if (!parsed.success) {
      const out: Record<string, string> = {};
      for (const i of parsed.error.issues) out[String(i.path[0])] ??= i.message;
      setErrors(out);
      return;
    }
    if (bal && bal.allowed > 0 && days > bal.remaining) {
      setErrors({});
      setFormError(
        `You asked for ${days} working day${days === 1 ? '' : 's'} but have ${bal.remaining} left of ${bal.name.toLowerCase()}.`,
      );
      return;
    }
    if (bal?.requiresAttachment && !file) {
      setErrors({ attachment: 'This leave type needs a supporting document.' });
      return;
    }
    setErrors({});
    create.mutate(
      { form: parsed.data, file },
      {
        onSuccess: (r) => {
          toast.success(
            'Leave request sent',
            approver ? `${approver} will review it.` : 'Your manager will review it.',
          );
          if (r.attachmentFailed)
            toast.info('Attachment not saved', 'Send the document to your manager directly.');
          onClose();
        },
        onError: (e) => {
          if (isApiError(e)) {
            setErrors(e.fieldErrors);
            setFormError(e.display);
          } else setFormError(errorMessage(e));
        },
      },
    );
  };

  return (
    <FormDialog
      name="leave-request"
      open={open}
      title="Request time off"
      description="Your manager is notified straight away."
      onClose={onClose}
      onSubmit={submit}
      submitLabel="Submit request"
      loading={create.isPending}
      error={formError}
    >
      <SField name="type" label="Type" error={errors.type} required>
        <Select
          data-testid="field-type"
          value={type}
          onChange={(e) => setType(e.target.value)}
          {...errProps('type', errors.type)}
        >
          {balances.map((b) => (
            <option key={b.type} value={b.type}>
              {b.name}
            </option>
          ))}
        </Select>
      </SField>
      <div className="grid gap-4 sm:grid-cols-2">
        <SField name="start" label="From" error={errors.start} required>
          <Input
            type="date"
            data-testid="field-start"
            value={start}
            onChange={(e) => {
              setStart(e.target.value);
              if (!end || end < e.target.value) setEnd(e.target.value);
            }}
            {...errProps('start', errors.start)}
          />
        </SField>
        <SField name="end" label="To" error={errors.end} required>
          <Input
            type="date"
            data-testid="field-end"
            value={end}
            min={start || undefined}
            onChange={(e) => setEnd(e.target.value)}
            {...errProps('end', errors.end)}
          />
        </SField>
      </div>
      {bal?.halfDayAllowed !== false ? (
        <SField
          name="half_day"
          label="Day length"
          error={errors.half_day}
          hint="Half days apply to a single day."
        >
          <Select
            data-testid="field-half_day"
            value={half}
            onChange={(e) => setHalf(e.target.value as 'none' | 'am' | 'pm')}
            {...errProps('half_day', errors.half_day)}
          >
            <option value="none">Full day(s)</option>
            <option value="am">Morning only (half day)</option>
            <option value="pm">Afternoon only (half day)</option>
          </Select>
        </SField>
      ) : null}
      <SField name="reason" label="Note to your manager" error={errors.reason}>
        <Textarea
          data-testid="field-reason"
          rows={3}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          {...errProps('reason', errors.reason)}
        />
      </SField>
      <SField
        name="attachment"
        label="Attachment (optional)"
        hint="Medical note or other document. PDF or image, up to 5 MB."
        error={errors.attachment}
      >
        <FileInput
          testId="field-attachment"
          label="Attachment"
          accept=".pdf,.jpg,.jpeg,.png,.webp"
          file={file}
          onPick={pickFile}
          onClear={() => setFile(null)}
          describedBy={errors.attachment ? 'err-attachment' : undefined}
          invalid={Boolean(errors.attachment)}
        />
      </SField>
      {start && end ? (
        <p
          data-testid="leave-preview"
          className="rounded-ctl bg-tint px-3 py-2 text-[13px] text-royal"
          aria-live="polite"
        >
          {days} working day{days === 1 ? '' : 's'} from {formatDate(start)} to {formatDate(end)}.
          {after !== null ? ` You will have ${after} day${after === 1 ? '' : 's'} left.` : ''}
          {approver ? ` ${approver} approves.` : ''}
        </p>
      ) : null}
    </FormDialog>
  );
}
