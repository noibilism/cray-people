'use client';

import { useEffect, useRef, useState } from 'react';
import { Button, Modal, useToast } from '@/components/ui';
import { useImportPeople } from '@/features/people/hooks';
import type { ImportSummary } from '@/features/people/schemas';
import { errorMessage } from '@/lib/errors';

const MAX_BYTES = 5 * 1024 * 1024;

/** A department name shared by two departments is refused per row; say how to fix the file. */
export function importErrorText(e: { row?: number | null | undefined; field?: string | null | undefined; message: string }): string {
  const where = e.row ? `Row ${e.row}: ` : '';
  if (e.field === 'department' && /more than one department/i.test(e.message)) {
    return `${where}the department name matches more than one department. Use its code or its full path, for example "Finance / Settlements".`;
  }
  return `${where}${e.field && e.field !== 'department' ? `${e.field} ` : ''}${e.message}`;
}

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
        if (s.committed === false) toast.error('Nothing was imported', 'Fix the rows listed and upload the file again.');
        else toast.success('Import finished', `${s.created} created`);
      },
      onError: (e) => setError(errorMessage(e)),
    });
  };

  return (
    <Modal open={open} onClose={onClose} title="Import people from CSV" description="Columns: first_name, last_name, email, plus optional entity, job_title, department, start_date. A department can be its code, its full path (Finance / Settlements) or its name. Optional bio columns: gender (male, female, other, prefer_not_to_say), marital_status (single, married, divorced, widowed, separated, other), nationality and country_of_residence (two letter codes), state_of_origin, lga, blood_group, genotype, alternate_phone, city, state, next_of_kin_name, next_of_kin_relationship, next_of_kin_phone, next_of_kin_address. Rows with a bad value are rejected with the reason.">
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
          <div
            data-testid="import-summary"
            role="status"
            className={`rounded-ctl px-3 py-2 text-[13px] ${summary.committed === false ? 'bg-bad-bg text-bad' : 'bg-good-bg text-good'}`}
          >
            <p className="font-extrabold">
              {summary.committed === false
                ? `Nothing was imported: ${summary.failed ?? summary.errors.length} row${(summary.failed ?? summary.errors.length) === 1 ? '' : 's'} need fixing`
                : `${summary.created} created${summary.updated ? `, ${summary.updated} updated` : ''}${summary.skipped ? `, ${summary.skipped} skipped` : ''}${summary.failed ? `, ${summary.failed} failed` : ''}`}
            </p>
            {summary.errors.length > 0 ? (
              <ul className="mt-1 list-disc pl-5 font-medium text-bad">
                {summary.errors.slice(0, 10).map((e, i) => (
                  <li key={i}>
                    {importErrorText(e)}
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
