'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import { Button, EmptyState, PageHeader, Panel, useToast } from '@/components/ui';
import { useStartOffboarding } from '@/features/lifecycle/hooks';
import { usePeople } from '@/features/people/hooks';
import { EXIT_REASONS, personName } from '@/features/people/schemas';
import { errorMessage, isApiError } from '@/lib/errors';
import { SelectField, TextField } from '../people/form';

/** /admin/offboarding: no list endpoint exists in the contract, so this page starts a case and opens it. */
export function StartOffboarding() {
  const router = useRouter();
  const toast = useToast();
  const [q, setQ] = useState('');
  const [dq, setDq] = useState('');
  const [emp, setEmp] = useState('');
  const [lastDay, setLastDay] = useState('');
  const [reason, setReason] = useState('resignation');
  const [errors, setErrors] = useState<Record<string, string>>({});
  useEffect(() => {
    const t = setTimeout(() => setDq(q), 300);
    return () => clearTimeout(t);
  }, [q]);
  const people = usePeople({ q: dq, entity: '', status: '', country: '' });
  const start = useStartOffboarding();
  const options = (people.data?.data ?? []).map((p) => ({ value: p.id, label: `${personName(p)}${p.job_title ? `, ${p.job_title}` : ''}` }));

  const submit = () => {
    const e: Record<string, string> = {};
    if (!emp) e.employee_id = 'Choose an employee';
    if (!lastDay) e.last_day = 'Last working day is required';
    setErrors(e);
    if (Object.keys(e).length) return;
    start.mutate(
      { employee_id: emp, last_day: lastDay, reason },
      {
        onSuccess: (r) => {
          toast.success('Offboarding started');
          router.push(`/admin/offboarding/${r.id}`);
        },
        onError: (err) => {
          if (isApiError(err) && err.isValidation && Object.keys(err.fieldErrors).length) setErrors(err.fieldErrors);
          else toast.error('Could not start offboarding', errorMessage(err));
        },
      },
    );
  };

  return (
    <div data-testid="page-admin-offboarding" className="flex flex-col gap-5">
      <PageHeader title="Offboarding" description="Start a leaver case. Access removal runs at 17:00 on the last day." />
      <Panel title="Start offboarding">
        <form
          data-testid="form-start-offboarding"
          className="grid max-w-xl gap-4"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <TextField name="search" label="Find employee" value={q} onChange={setQ} hint="Type a name or email" />
          <SelectField name="employee_id" label="Employee" required value={emp} onChange={setEmp} options={options} placeholder="Select an employee" error={errors.employee_id} />
          <TextField name="last_day" label="Last working day" type="date" required value={lastDay} onChange={setLastDay} error={errors.last_day} />
          <SelectField name="reason" label="Reason" required value={reason} onChange={setReason} options={EXIT_REASONS} error={errors.reason} />
          <div>
            <Button type="submit" variant="danger" data-testid="btn-submit" loading={start.isPending}>
              Start offboarding
            </Button>
          </div>
        </form>
      </Panel>
      <EmptyState icon="flag" title="Open cases appear on each employee record" description="Terminating an employee from their record also starts offboarding." />
    </div>
  );
}
