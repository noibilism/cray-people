import { formatMoney } from '@/lib/format';
import { titleCase } from '@/features/workflow/util';
import type { ConfigItem } from '@/features/admin-payroll/schemas';

export interface FieldSpec {
  name: string;
  label: string;
  type: 'text' | 'money' | 'number' | 'select' | 'date' | 'employee';
  options?: { value: string; label: string }[];
  required?: boolean;
  hint?: string;
}

export interface ColumnSpec {
  key: string;
  header: string;
  align?: 'left' | 'right';
  render: (item: ConfigItem, currency: string) => string;
}

export interface ConfigSpec {
  tab: string;
  kind: string;
  title: string;
  description: string;
  noun: string;
  addLabel: string;
  fields: FieldSpec[];
  columns: ColumnSpec[];
}

export const str = (i: ConfigItem, k: string): string => {
  const v = i[k];
  return typeof v === 'string' || typeof v === 'number' ? String(v) : '';
};
export const num = (i: ConfigItem, k: string): number | null => {
  const v = i[k];
  return typeof v === 'number' ? v : null;
};
const text = (k: string) => (i: ConfigItem) => str(i, k) || '-';
const money = (k: string) => (i: ConfigItem, cur: string) =>
  formatMoney(num(i, k), str(i, 'currency') || cur);
const label = (k: string) => (i: ConfigItem) => (str(i, k) ? titleCase(str(i, k)) : '-');
const pct = (k: string) => (i: ConfigItem) => (num(i, k) === null ? '-' : `${num(i, k)}%`);

export const CONFIG_SPECS: ConfigSpec[] = [
  {
    tab: 'pay-groups',
    kind: 'pay-groups',
    title: 'Pay schedules',
    description: 'How often and on which day each entity pays. One is created for every entity, so most companies never change it.',
    noun: 'pay schedule',
    addLabel: 'Add pay schedule',
    fields: [
      { name: 'name', label: 'Name', type: 'text', required: true },
      {
        name: 'frequency',
        label: 'Frequency',
        type: 'select',
        required: true,
        options: [
          { value: 'monthly', label: 'Monthly' },
          { value: 'bi_weekly', label: 'Every two weeks' },
          { value: 'weekly', label: 'Weekly' },
        ],
      },
      { name: 'pay_day', label: 'Pay day of month', type: 'number', hint: '1 to 31' },
    ],
    columns: [
      { key: 'name', header: 'Name', render: text('name') },
      { key: 'frequency', header: 'Frequency', render: label('frequency') },
      { key: 'pay_day', header: 'Pay day', render: text('pay_day') },
      { key: 'currency', header: 'Currency', render: text('currency') },
      { key: 'employee_count', header: 'Employees', align: 'right', render: text('employee_count') },
    ],
  },
  {
    tab: 'structures',
    kind: 'structures',
    title: 'Pay splits',
    description: 'How gross pay divides into basic pay and allowances. A pay structure can use one.',
    noun: 'pay split',
    addLabel: 'Add pay split',
    fields: [
      { name: 'name', label: 'Name', type: 'text', required: true },
      { name: 'description', label: 'Description', type: 'text' },
      { name: 'basic_percent', label: 'Basic pay, % of gross', type: 'number', required: true },
      { name: 'allowances_percent', label: 'Allowances, % of gross', type: 'number', required: true },
    ],
    columns: [
      { key: 'name', header: 'Name', render: text('name') },
      { key: 'description', header: 'Description', render: text('description') },
      { key: 'basic_percent', header: 'Basic', align: 'right', render: pct('basic_percent') },
      { key: 'allowances_percent', header: 'Allowances', align: 'right', render: pct('allowances_percent') },
      { key: 'employee_count', header: 'Employees', align: 'right', render: text('employee_count') },
    ],
  },
  {
    tab: 'bonuses',
    kind: 'bonuses',
    title: 'Bonuses and allowances',
    description: 'Items that can be added to a run, each with a payroll code.',
    noun: 'bonus',
    addLabel: 'Add bonus',
    fields: [
      { name: 'name', label: 'Name', type: 'text', required: true },
      { name: 'code', label: 'Payroll code', type: 'text', required: true },
      {
        name: 'type',
        label: 'Type',
        type: 'select',
        required: true,
        options: [
          { value: 'one_off', label: 'One off' },
          { value: 'recurring', label: 'Recurring' },
        ],
      },
      { name: 'amount', label: 'Default amount', type: 'money' },
    ],
    columns: [
      { key: 'name', header: 'Item', render: text('name') },
      { key: 'code', header: 'Payroll code', render: text('code') },
      { key: 'type', header: 'Type', render: label('type') },
      { key: 'amount_minor', header: 'Default amount', align: 'right', render: money('amount_minor') },
    ],
  },
  {
    tab: 'loans',
    kind: 'loans',
    title: 'Staff loans',
    description: 'Instalments are deducted automatically until the balance is cleared.',
    noun: 'loan',
    addLabel: 'Add loan',
    fields: [
      { name: 'employee_id', label: 'Employee', type: 'employee', required: true },
      { name: 'principal', label: 'Amount lent', type: 'money', required: true },
      { name: 'instalment', label: 'Monthly instalment', type: 'money', required: true },
      { name: 'start_date', label: 'First deduction', type: 'date' },
    ],
    columns: [
      { key: 'employee_name', header: 'Employee', render: text('employee_name') },
      { key: 'principal_minor', header: 'Lent', align: 'right', render: money('principal_minor') },
      { key: 'instalment_minor', header: 'Instalment', align: 'right', render: money('instalment_minor') },
      { key: 'balance_minor', header: 'Balance', align: 'right', render: money('balance_minor') },
      { key: 'status', header: 'Status', render: label('status') },
    ],
  },
  {
    tab: 'deductions',
    kind: 'deductions',
    title: 'Other deductions',
    description: 'Voluntary and court-ordered deductions beyond statutory items.',
    noun: 'deduction',
    addLabel: 'Add deduction',
    fields: [
      { name: 'name', label: 'Name', type: 'text', required: true },
      { name: 'code', label: 'Payroll code', type: 'text', required: true },
      {
        name: 'method',
        label: 'Method',
        type: 'select',
        required: true,
        options: [
          { value: 'fixed', label: 'Fixed amount' },
          { value: 'percent', label: 'Percent of gross' },
        ],
      },
      { name: 'amount', label: 'Amount (fixed method)', type: 'money' },
      { name: 'percent', label: 'Percent (percent method)', type: 'number' },
    ],
    columns: [
      { key: 'name', header: 'Name', render: text('name') },
      { key: 'code', header: 'Payroll code', render: text('code') },
      { key: 'method', header: 'Method', render: label('method') },
      {
        key: 'value',
        header: 'Value',
        align: 'right',
        render: (i, cur) =>
          str(i, 'method') === 'percent' ? pct('percent')(i) : money('amount_minor')(i, cur),
      },
    ],
  },
];
