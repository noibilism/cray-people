'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useMemo, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { Input, Select } from '@/components/ui/Form';
import { FilterBar } from '@/components/ui/FilterBar';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { formatDate, formatMoney } from '@/lib/format';
import { useSession } from '@/lib/auth/context';
import { useConfigList, useCreateRun, useEntities, useRuns } from '@/features/admin-payroll/hooks';
import { periodLabel, runStatus } from '@/features/admin-payroll/schemas';
import { splitApiError } from '@/features/workflow/util';
import { useDefaultCurrency } from '@/features/workflow/hooks';
import { FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { StatusChip } from '@/components/admin/workflow/StatusChip';

const PERIOD = /^\d{4}-(0[1-9]|1[0-2])$/;

function currentPeriod(): string {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Africa/Lagos',
    year: 'numeric',
    month: '2-digit',
  }).formatToParts(new Date());
  const y = parts.find((p) => p.type === 'year')?.value ?? '';
  const m = parts.find((p) => p.type === 'month')?.value ?? '';
  return `${y}-${m}`;
}

export function RunsPanel() {
  const router = useRouter();
  const { can } = useSession();
  const [year, setYear] = useState('');
  const [status, setStatus] = useState('');
  const [entity, setEntity] = useState('');
  const [years, setYears] = useState<string[]>([]);
  const runs = useRuns({ year, status, entity });
  const entities = useEntities();
  const rows = useMemo(() => runs.data?.data ?? [], [runs.data]);
  const cur = useDefaultCurrency(rows[0]?.currency);

  // Keep every year seen so the filter does not collapse to the selected one.
  useEffect(() => {
    const seen = rows.map((r) => r.period.slice(0, 4)).filter((y) => /^\d{4}$/.test(y));
    if (seen.length) setYears((prev) => [...new Set([...prev, ...seen])].sort((a, b) => b.localeCompare(a)));
  }, [rows]);

  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ entity: '', pay_group: '', period: currentPeriod() });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const groups = useConfigList('pay-groups');
  const create = useCreateRun((id) => {
    setOpen(false);
    router.push(`/admin/payroll/runs/${id}`);
  });

  const submit = async () => {
    const errs: Record<string, string> = {};
    if (!f.entity) errs.entity = 'Choose an entity';
    if (!f.pay_group) errs.pay_group = 'Choose a pay group';
    if (!PERIOD.test(f.period)) errs.period = 'Use the format YYYY-MM, for example 2026-12';
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length) return;
    try {
      await create.mutateAsync(f);
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };

  return (
    <Panel
      title="Payroll runs"
      description="Every run for the selected filters, newest first. Open one to review, approve or pay."
      actions={
        can('payroll:run') ? (
          <Button
            icon="plus"
            data-testid="btn-new-run"
            onClick={() => {
              setErrors({});
              setFormError(null);
              setF((p) => ({ ...p, period: currentPeriod() }));
              setOpen(true);
            }}
          >
            New run
          </Button>
        ) : null
      }
    >
      <FilterBar className="mb-4">
        <label className="flex items-center gap-2 text-[13px] font-bold">
          Year
          <Select
            data-testid="filter-year"
            className="w-32"
            value={year}
            onChange={(e) => setYear(e.target.value)}
          >
            <option value="">All years</option>
            {years.map((y) => (
              <option key={y} value={y}>
                {y}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex items-center gap-2 text-[13px] font-bold">
          Status
          <Select
            data-testid="filter-status"
            className="w-44"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
          >
            <option value="">All statuses</option>
            {['draft', 'calculated', 'pending_approval', 'approved', 'rejected', 'paid', 'reversed'].map(
              (s) => (
                <option key={s} value={s}>
                  {runStatus(s).label}
                </option>
              ),
            )}
          </Select>
        </label>
        <label className="flex items-center gap-2 text-[13px] font-bold">
          Entity
          <Select
            data-testid="filter-entity"
            className="w-52"
            value={entity}
            onChange={(e) => setEntity(e.target.value)}
          >
            <option value="">All entities</option>
            {(entities.data?.data ?? []).map((en) => (
              <option key={en.id} value={en.id}>
                {en.name}
              </option>
            ))}
          </Select>
        </label>
      </FilterBar>

      <QueryState
        query={runs}
        isEmpty={rows.length === 0}
        empty={{
          title: 'No payroll runs match',
          description: 'Change the filters, or start a new run for the next pay period.',
        }}
      >
        <div data-testid="list-payroll-runs">
          <Table caption="Payroll runs" minWidth={900}>
            <THead>
              <tr>
                <Th>Period</Th>
                <Th>Entity</Th>
                <Th>Pay group</Th>
                <Th align="right">People</Th>
                <Th align="right">Gross</Th>
                <Th align="right">Net</Th>
                <Th>Pay date</Th>
                <Th>Status</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((r) => {
                const meta = runStatus(r.status);
                const c = r.currency || cur;
                return (
                  <Tr
                    key={r.id}
                    interactive
                    data-testid="row-payroll-runs"
                    onClick={() => router.push(`/admin/payroll/runs/${r.id}`)}
                  >
                    <Td>
                      <Link
                        href={`/admin/payroll/runs/${r.id}`}
                        className="font-extrabold text-royal hover:underline"
                        onClick={(e) => e.stopPropagation()}
                      >
                        {periodLabel(r.period)}
                      </Link>
                    </Td>
                    <Td>{r.entity_name ?? '-'}</Td>
                    <Td>{r.pay_group_name ?? '-'}</Td>
                    <Td align="right">{r.employee_count ?? '-'}</Td>
                    <Td align="right">{formatMoney(r.total_gross_minor, c)}</Td>
                    <Td align="right">{formatMoney(r.total_net_minor, c)}</Td>
                    <Td>{formatDate(r.pay_date)}</Td>
                    <Td>
                      <StatusChip thing="run" kind={meta.kind} label={meta.label} />
                    </Td>
                  </Tr>
                );
              })}
            </TBody>
          </Table>
        </div>
      </QueryState>

      <FormDialog
        open={open}
        onClose={() => setOpen(false)}
        testid="payroll-run"
        title="New payroll run"
        description="Pick the entity, pay group and period. Calculation happens on the next screen."
        submitLabel="Create run"
        loading={create.isPending}
        error={formError}
        onSubmit={submit}
      >
        <FormField name="entity" label="Entity" required error={errors.entity}>
          <Select
            data-testid="field-entity"
            value={f.entity}
            onChange={(e) => setF((p) => ({ ...p, entity: e.target.value }))}
          >
            <option value="">Select an entity</option>
            {(entities.data?.data ?? []).map((en) => (
              <option key={en.id} value={en.id}>
                {en.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField name="pay_group" label="Pay group" required error={errors.pay_group}>
          <Select
            data-testid="field-pay_group"
            value={f.pay_group}
            onChange={(e) => setF((p) => ({ ...p, pay_group: e.target.value }))}
          >
            <option value="">Select a pay group</option>
            {(groups.data?.data ?? []).map((g) => (
              <option key={g.id} value={g.id}>
                {typeof g.name === 'string' ? g.name : g.id}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField
          name="period"
          label="Period"
          required
          hint="Year and month, for example 2026-12"
          error={errors.period}
        >
          <Input
            data-testid="field-period"
            value={f.period}
            placeholder="YYYY-MM"
            maxLength={8}
            onChange={(e) => setF((p) => ({ ...p, period: e.target.value.trim() }))}
          />
        </FormField>
      </FormDialog>
    </Panel>
  );
}
