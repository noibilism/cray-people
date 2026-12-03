'use client';

import { useRef, useState } from 'react';
import { Button } from '@/components/ui';
import { formatBytes } from '@/lib/format';
import { Fld } from './forms';
import { validateFile, type FileRule } from '@/features/ops/files';

/** File input with client-side validation (type, size, signature). Server validation still applies. */
export function FileInput({
  name,
  label,
  rule,
  file,
  onFile,
  error,
  onError,
  hint,
  required,
}: {
  name: string;
  label: string;
  rule: FileRule;
  file: File | null;
  onFile: (f: File | null) => void;
  error?: string | undefined;
  onError: (msg: string | undefined) => void;
  hint?: string;
  required?: boolean;
}) {
  const ref = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  return (
    <Fld name={name} label={label} error={error} hint={hint} required={required}>
      {(p) => (
        <div className="flex flex-wrap items-center gap-3">
          <input
            {...p}
            ref={ref}
            type="file"
            accept={rule.accept}
            aria-busy={busy || undefined}
            className="block w-full text-sm file:mr-3 file:h-9 file:rounded-ctl file:border file:border-[#D5E2F5] file:bg-white file:px-3 file:text-[13px] file:font-bold"
            onChange={async (e) => {
              const f = e.target.files?.[0] ?? null;
              if (!f) {
                onFile(null);
                onError(undefined);
                return;
              }
              setBusy(true);
              const msg = await validateFile(f, rule);
              setBusy(false);
              if (msg) {
                onFile(null);
                onError(msg);
                if (ref.current) ref.current.value = '';
              } else {
                onError(undefined);
                onFile(f);
              }
            }}
          />
          {file ? (
            <span className="flex items-center gap-2 text-xs text-muted">
              {file.name} · {formatBytes(file.size)}
              <Button
                size="sm"
                variant="ghost"
                aria-label={`Remove ${file.name}`}
                onClick={() => {
                  onFile(null);
                  if (ref.current) ref.current.value = '';
                }}
              >
                Remove
              </Button>
            </span>
          ) : null}
        </div>
      )}
    </Fld>
  );
}
