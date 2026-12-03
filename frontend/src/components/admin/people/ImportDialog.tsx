'use client';

import { useEffect, useRef, useState } from 'react';
import { Button, Modal, useToast } from '@/components/ui';
import { useImportPeople } from '@/features/people/hooks';
import type { ImportSummary } from '@/features/people/schemas';
import { errorMessage } from '@/lib/errors';

const MAX_BYTES = 5 * 1024 * 1024;

export function ImportDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const input = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);
  const [summary, setSummary] = useState<ImportSummary | null>(null);
  const imp = useImportPeople();

  useEffect(() => {
    if (open) {
      setError(null);
      setSummary(null);
    }
  }, [open]);

  const submit = () => {
    const file = input.current?.files?.[0];
    if (!file) return setError('Choose a CSV file first.');
    if (!/\.csv$/i.test(file.name)) return setError('Only .csv files are accepted.');
    if (file.size > MAX_BYTES) return setError('The file is larger than 5 MB.');
    setError(null);
    imp.mutate(file, {
      onSuccess: (s) => {
        setSummary(s);
        toast.success('Import finished', `${s.created} created`);
      },
      onError: (e) => setError(errorMessage(e)),
    });
  };

  return (
    <Modal open={open} onClose={onClose} title="Import people from CSV" description="Columns: first_name, last_name, email, plus optional entity, job_title, department, start_date.">
      <form
        data-testid="dialog-import"
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <div>
          <label htmlFor="import-file" className="mb-1.5 block text-[13px] font-bold">
            CSV file
          </label>
          <input id="import-file" ref={input} type="file" accept=".csv,text/csv" data-testid="field-file" className="block w-full text-sm" />
        </div>
        {error ? (
          <p role="alert" data-testid="form-error" className="rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad">
            {error}
          </p>
        ) : null}
        {summary ? (
          <div data-testid="import-summary" role="status" className="rounded-ctl bg-good-bg px-3 py-2 text-[13px] text-good">
            <p className="font-extrabold">
              {summary.created} created
              {summary.updated ? `, ${summary.updated} updated` : ''}
              {summary.skipped ? `, ${summary.skipped} skipped` : ''}
            </p>
            {summary.errors.length > 0 ? (
              <ul className="mt-1 list-disc pl-5 font-medium text-bad">
                {summary.errors.slice(0, 10).map((e, i) => (
                  <li key={i}>
                    {e.row != null ? `Row ${e.row}: ` : ''}
                    {e.message}
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}
        <div className="flex justify-end gap-2.5 border-t border-line pt-4">
          <Button type="button" variant="outline" data-testid="btn-cancel" onClick={onClose}>
            {summary ? 'Close' : 'Cancel'}
          </Button>
          <Button type="submit" data-testid="btn-submit" loading={imp.isPending}>
            Import
          </Button>
        </div>
      </form>
    </Modal>
  );
}
