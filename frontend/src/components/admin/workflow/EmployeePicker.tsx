'use client';

import { useId, useState } from 'react';
import { Input, Select } from '@/components/ui/Form';
import { fullName } from '@/features/workflow/util';
import { useDebouncedValue } from '@/features/workflow/hooks';
import { usePeopleSearch } from '@/features/admin-payroll/hooks';

/** Search box plus result list. `field-<name>` sits on the select that holds the chosen id. */
export function EmployeePicker({
  name = 'employee_id',
  value,
  onChange,
}: {
  name?: string;
  value: string;
  onChange: (id: string) => void;
}) {
  const searchId = useId();
  const [q, setQ] = useState('');
  const dq = useDebouncedValue(q, 250);
  const res = usePeopleSearch(dq);
  const rows = res.data?.data ?? [];
  return (
    <div className="space-y-2">
      <Input
        id={searchId}
        type="search"
        placeholder="Type at least 2 letters of a name"
        aria-label="Search employees"
        value={q}
        onChange={(e) => setQ(e.target.value)}
      />
      <Select
        data-testid={`field-${name}`}
        aria-label="Employee"
        value={value}
        onChange={(e) => onChange(e.target.value)}
      >
        <option value="">
          {res.isFetching ? 'Searching…' : rows.length ? 'Select an employee' : 'No results yet'}
        </option>
        {rows.map((p) => (
          <option key={p.id} value={p.id}>
            {fullName(p)}
            {p.department_path || p.department ? ` · ${p.department_path || p.department}` : ''}
          </option>
        ))}
      </Select>
    </div>
  );
}
