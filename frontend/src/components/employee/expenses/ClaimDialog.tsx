'use client';

import Image from 'next/image';
import { useEffect, useMemo, useState } from 'react';
import { Input, Select, Textarea, useToast } from '@/components/ui';
import { FormDialog } from '@/components/employee/selfservice/Dialogs';
import { FileInput } from '@/components/employee/selfservice/FileInput';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { fileTypeOk, toMinor, todayLagos } from '@/features/selfservice/common';
import { useSession } from '@/lib/auth/context';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatMoney } from '@/lib/format';
import { Button } from '@/components/ui';
import { useCreateExpense, useExpensePolicy } from '@/features/expenses/hooks';
import {
  FALLBACK_CATEGORIES,
  RECEIPT_EXT,
  RECEIPT_MAX,
  RECEIPT_TYPES,
  expenseFormSchema,
} from '@/features/expenses/schemas';

const CURRENCIES = ['NGN', 'GHS', 'KES', 'USD', 'GBP', 'EUR', 'CAD', 'ZAR'];

type Check = { label: string; state: 'pass' | 'warn' | 'info' };

export function ClaimDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const { session } = useSession();
  const policyQ = useExpensePolicy();
  const policy = policyQ.data;
  const create = useCreateExpense();
  const categories = policy?.categories.length ? policy.categories : FALLBACK_CATEGORIES;
  const defaultCurrency = policy?.currency ?? session?.tenant.default_currency ?? 'USD';

  const [category, setCategory] = useState('');
  const [amount, setAmount] = useState('');
  const [currency, setCurrency] = useState(defaultCurrency);
  const [date, setDate] = useState('');
  const [description, setDescription] = useState('');
  const [merchant, setMerchant] = useState('');
  const [receipt, setReceipt] = useState<File | null>(null);
  const [preview, setPreview] = useState<string | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [serverPolicy, setServerPolicy] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setCategory('');
    setAmount('');
    setCurrency(defaultCurrency);
    setDate(todayLagos());
    setDescription('');
    setMerchant('');
    setReceipt(null);
    setErrors({});
    setFormError(null);
    setServerPolicy(null);
  }, [open, defaultCurrency]);

  useEffect(() => {
    if (!receipt || !receipt.type.startsWith('image/') || receipt.type === 'image/heic') {
      setPreview(null);
      return;
    }
    const url = URL.createObjectURL(receipt);
    setPreview(url);
    return () => URL.revokeObjectURL(url);
  }, [receipt]);

  const currencies = useMemo(() => Array.from(new Set([defaultCurrency, ...CURRENCIES])), [defaultCurrency]);
  const cat = categories.find((c) => c.value === category);
  const minor = toMinor(amount, currency);
  const overLimit =
    minor !== null && cat?.limit != null && minor > cat.limit && (policy?.currency ?? currency) === currency;
  const warning =
    serverPolicy ??
    (overLimit && cat?.limit != null
      ? `This is above the ${cat.label.toLowerCase()} limit of ${formatMoney(cat.limit, currency)}. You can still submit. Finance reviews anything over the limit.`
      : null);

  const checks: Check[] = [
    receipt
      ? { label: 'Receipt attached', state: 'pass' }
      : { label: 'Receipt attached (add one before submitting)', state: 'warn' },
    cat?.limit != null && minor !== null
      ? overLimit
        ? { label: `Over the ${cat.label.toLowerCase()} limit`, state: 'warn' }
        : {
            label: `Within the ${cat.label.toLowerCase()} limit of ${formatMoney(cat.limit, currency)}`,
            state: 'pass',
          }
      : { label: 'Category limit checked on submit', state: 'info' },
    date && policy
      ? (Date.parse(todayLagos()) - Date.parse(date)) / 86_400_000 > policy.submitWithinDays
        ? { label: `Older than ${policy.submitWithinDays} days`, state: 'warn' }
        : { label: `Submitted within ${policy.submitWithinDays} days`, state: 'pass' }
      : { label: 'Submission window checked on submit', state: 'info' },
    { label: 'Duplicate check runs on submit', state: 'info' },
  ];

  const pick = (f: File | null) => {
    if (!f) return setReceipt(null);
    if (!fileTypeOk(f, RECEIPT_TYPES, RECEIPT_EXT)) {
      setReceipt(null);
      setErrors((e) => ({ ...e, receipt: 'Receipts must be a JPG, PNG, WebP, HEIC or PDF file.' }));
      return;
    }
    if (f.size > RECEIPT_MAX) {
      setReceipt(null);
      setErrors((e) => ({ ...e, receipt: 'That file is over 10 MB.' }));
      return;
    }
    setErrors((e) => Object.fromEntries(Object.entries(e).filter(([k]) => k !== 'receipt')));
    setReceipt(f);
  };

  const run = (submit: boolean) => {
    setFormError(null);
    setServerPolicy(null);
    const p = expenseFormSchema.safeParse({ category, amount, currency, date, description, merchant });
    const out: Record<string, string> = {};
    if (!p.success) for (const i of p.error.issues) out[String(i.path[0])] ??= i.message;
    const m = toMinor(amount, currency);
    if (amount && (m === null || m <= 0)) out.amount = 'Enter a positive amount, for example 12500.50';
    if (errors.receipt) out.receipt = errors.receipt;
    if (Object.keys(out).length || !p.success || m === null) {
      setErrors(out);
      return;
    }
    setErrors({});
    create.mutate(
      {
        body: {
          category: p.data.category,
          amount_minor: m,
          currency: p.data.currency,
          date: p.data.date,
          description: p.data.description,
          ...(p.data.merchant ? { merchant: p.data.merchant } : {}),
        },
        receipt,
        submit,
      },
      {
        onSuccess: (r) => {
          toast.success(submit ? 'Claim submitted' : 'Draft saved', r.policyMessage ?? undefined);
          onClose();
        },
        onError: (e) => {
          const draft = (e as { savedDraftId?: string }).savedDraftId;
          if (draft) {
            toast.info('Saved as a draft', 'Open it from your claims to finish.');
            onClose();
            toast.error(
              `Could not ${(e as { step?: string }).step === 'receipt' ? 'upload the receipt' : 'submit the claim'}`,
              errorMessage(e),
            );
            return;
          }
          if (isApiError(e)) {
            setErrors(e.fieldErrors);
            if (e.isValidation) setServerPolicy(e.message);
          }
          setFormError(errorMessage(e));
        },
      },
    );
  };

  return (
    <FormDialog
      name="expense-claim"
      open={open}
      title="New expense"
      description="Add the receipt first, then check the details."
      onClose={onClose}
      onSubmit={() => run(true)}
      submitLabel="Submit for approval"
      loading={create.isPending}
      error={formError}
      secondary={
        <Button
          variant="outline"
          data-testid="btn-save-draft"
          disabled={create.isPending}
          onClick={() => run(false)}
        >
          Save draft
        </Button>
      }
    >
      <SField name="receipt" label="Receipt" hint="Photo or PDF, up to 10 MB." error={errors.receipt}>
        <FileInput
          testId="field-receipt"
          label="Receipt"
          accept=".jpg,.jpeg,.png,.webp,.heic,.pdf"
          camera
          file={receipt}
          onPick={pick}
          onClear={() => setReceipt(null)}
          describedBy={errors.receipt ? 'err-receipt' : undefined}
          invalid={Boolean(errors.receipt)}
        />
      </SField>
      {receipt ? (
        <div data-testid="receipt-preview" className="flex items-center gap-3 rounded-xl bg-page p-3">
          {preview ? (
            <Image
              src={preview}
              alt="Receipt preview"
              width={72}
              height={72}
              unoptimized
              className="h-[72px] w-[72px] rounded-lg object-cover"
            />
          ) : (
            <span className="flex h-[72px] w-[72px] items-center justify-center rounded-lg bg-tint text-xs font-extrabold text-royal">
              {receipt.name.split('.').pop()?.toUpperCase()}
            </span>
          )}
          <p className="min-w-0 truncate text-[13px] font-semibold">{receipt.name}</p>
        </div>
      ) : null}
      <SField name="merchant" label="Merchant" error={errors.merchant}>
        <Input
          data-testid="field-merchant"
          value={merchant}
          onChange={(e) => setMerchant(e.target.value)}
          {...errProps('merchant', errors.merchant)}
        />
      </SField>
      <div className="grid gap-4 sm:grid-cols-2">
        <SField name="date" label="Date" error={errors.date} required>
          <Input
            type="date"
            data-testid="field-date"
            value={date}
            max={todayLagos()}
            onChange={(e) => setDate(e.target.value)}
            {...errProps('date', errors.date)}
          />
        </SField>
        <SField name="category" label="Category" error={errors.category} required>
          <Select
            data-testid="field-category"
            value={category}
            onChange={(e) => setCategory(e.target.value)}
            {...errProps('category', errors.category)}
          >
            <option value="">Choose</option>
            {categories.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </Select>
        </SField>
      </div>
      <div className="grid gap-4 sm:grid-cols-[1fr_130px]">
        <SField name="amount" label="Amount" error={errors.amount} required>
          <Input
            inputMode="decimal"
            data-testid="field-amount"
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            {...errProps('amount', errors.amount)}
          />
        </SField>
        <SField name="currency" label="Currency" error={errors.currency}>
          <Select
            data-testid="field-currency"
            value={currency}
            onChange={(e) => setCurrency(e.target.value)}
            {...errProps('currency', errors.currency)}
          >
            {currencies.map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </Select>
        </SField>
      </div>
      <SField name="description" label="Business reason" error={errors.description} required>
        <Textarea
          data-testid="field-description"
          rows={3}
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          {...errProps('description', errors.description)}
        />
      </SField>
      {warning ? (
        <p
          data-testid="policy-warning"
          role="alert"
          className="rounded-ctl bg-warn-bg px-3 py-2 text-[13px] font-semibold text-warn"
        >
          {warning}
        </p>
      ) : null}
      <div className="rounded-xl bg-page p-3" data-testid="policy-checks">
        <p className="mb-1.5 text-xs font-extrabold tracking-wide text-muted">POLICY CHECKS</p>
        <ul className="space-y-1 text-[13px]">
          {checks.map((c) => (
            <li key={c.label} className="flex justify-between gap-3">
              <span>{c.label}</span>
              <span
                className={
                  c.state === 'pass'
                    ? 'font-bold text-good'
                    : c.state === 'warn'
                      ? 'font-bold text-warn'
                      : 'text-muted'
                }
              >
                {c.state === 'pass' ? 'Pass' : c.state === 'warn' ? 'Check' : 'Later'}
              </span>
            </li>
          ))}
        </ul>
      </div>
    </FormDialog>
  );
}
