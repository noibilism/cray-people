'use client';

import { useState } from 'react';
import { z } from 'zod';
import { useToast } from '@/components/ui';
import {
  FormModal,
  SelectField,
  TextField,
  apiErrors,
  zodErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import { FORMATS, FREQUENCIES, useScheduleMutations } from '@/features/reports';

const WEEKDAYS = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday'];
const email = z.string().email();

const schema = z.object({
  frequency: z.enum(['daily', 'weekly', 'monthly']),
  time: z.string().regex(/^\d{2}:\d{2}$/, 'Pick a time'),
  recipients: z
    .string()
    .transform((s) =>
      s
        .split(/[,;\s]+/)
        .map((x) => x.trim())
        .filter(Boolean),
    )
    .pipe(
      z
        .array(email, { message: 'Enter valid email addresses' })
        .min(1, 'Add at least one recipient')
        .max(20, 'No more than 20 recipients'),
    ),
  format: z.enum(FORMATS),
});

export interface ScheduleTarget {
  report_id?: string;
  definition_id?: string;
  name: string;
}

/** Schedule a library report or a saved definition. Recipients get a link that expires. */
export function ScheduleDialog({
  open,
  onClose,
  target,
  choices,
}: {
  open: boolean;
  onClose: () => void;
  target?: ScheduleTarget | undefined;
  choices?: { id: string; name: string }[] | undefined;
}) {
  const { create } = useScheduleMutations();
  const toast = useToast();
  const [v, setV] = useState({
    report: '',
    frequency: 'weekly',
    day: 'monday',
    dom: '1',
    time: '08:00',
    recipients: '',
    format: 'xlsx',
  });
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    const errs: Errors = {};
    const r = schema.safeParse(v);
    if (!r.success) Object.assign(errs, zodErrors(r.error));
    const reportId = target?.report_id ?? v.report;
    if (!target && !reportId) errs.report = 'Choose a report';
    setErrors(errs);
    if (!r.success || Object.keys(errs).length) return;
    create.mutate(
      {
        ...(target?.definition_id ? { definition_id: target.definition_id } : { report_id: reportId }),
        frequency: r.data.frequency,
        day: r.data.frequency === 'weekly' ? v.day : r.data.frequency === 'monthly' ? v.dom : '',
        time: r.data.time,
        recipients: r.data.recipients,
        format: r.data.format,
      },
      {
        onSuccess: () => {
          toast.success('Report scheduled', target?.name ?? choices?.find((c) => c.id === reportId)?.name);
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setErrors(a.fields);
          setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="schedule"
      title="Schedule report"
      description={target ? target.name : 'Runs automatically and sends a link that expires after 7 days.'}
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel="Schedule"
      loading={create.isPending}
      formError={formError}
    >
      {!target ? (
        <SelectField
          name="report"
          label="Report"
          required
          value={v.report}
          onChange={(report) => setV({ ...v, report })}
          error={errors.report}
          options={[
            { value: '', label: 'Choose a report' },
            ...(choices ?? []).map((c) => ({ value: c.id, label: c.name })),
          ]}
        />
      ) : null}
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          name="frequency"
          label="Frequency"
          value={v.frequency}
          onChange={(frequency) => setV({ ...v, frequency })}
          options={FREQUENCIES}
          error={errors.frequency}
        />
        {v.frequency === 'weekly' ? (
          <SelectField
            name="day"
            label="On"
            value={v.day}
            onChange={(day) => setV({ ...v, day })}
            options={WEEKDAYS.map((d) => ({ value: d, label: d.charAt(0).toUpperCase() + d.slice(1) }))}
          />
        ) : v.frequency === 'monthly' ? (
          <SelectField
            name="day_of_month"
            label="Day of month"
            value={v.dom}
            onChange={(dom) => setV({ ...v, dom })}
            options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }))}
          />
        ) : (
          <div />
        )}
        <TextField
          name="time"
          label="At"
          type="time"
          value={v.time}
          onChange={(time) => setV({ ...v, time })}
          error={errors.time}
          hint="Africa/Lagos time"
        />
        <SelectField
          name="format"
          label="Format"
          value={v.format}
          onChange={(format) => setV({ ...v, format })}
          options={FORMATS.map((f) => ({ value: f, label: f.toUpperCase() }))}
          error={errors.format}
        />
      </div>
      <TextField
        name="recipients"
        label="Send to"
        required
        value={v.recipients}
        onChange={(recipients) => setV({ ...v, recipients })}
        error={errors.recipients}
        placeholder="finance@company.com, hr@company.com"
        hint="Separate addresses with commas. Every run is written to the audit log."
      />
    </FormModal>
  );
}
