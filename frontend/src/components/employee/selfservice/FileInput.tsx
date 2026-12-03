'use client';

import { useId, useRef } from 'react';
import { Button } from '@/components/ui';
import { formatBytes } from '@/lib/format';

/** Native file input (visible to assistive tech) with an optional camera button for phones. */
export function FileInput({
  testId,
  label,
  accept,
  file,
  onPick,
  onClear,
  camera,
  describedBy,
  invalid,
}: {
  testId: string;
  label: string;
  accept: string;
  file: File | null;
  onPick: (f: File | null) => void;
  onClear?: () => void;
  camera?: boolean;
  describedBy?: string;
  invalid?: boolean;
}) {
  const id = useId();
  const cam = useRef<HTMLInputElement>(null);
  return (
    <div className="space-y-2">
      <input
        id={id}
        type="file"
        data-testid={testId}
        accept={accept}
        aria-label={label}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        onChange={(e) => onPick(e.target.files?.[0] ?? null)}
        className="block w-full text-sm file:mr-3 file:h-10 file:rounded-ctl file:border file:border-[#D5E2F5] file:bg-white file:px-4 file:text-sm file:font-bold file:text-navy"
      />
      {camera ? (
        <>
          <input
            ref={cam}
            type="file"
            accept="image/*"
            capture="environment"
            data-testid={`${testId}-camera`}
            aria-label="Take a photo of the receipt"
            className="sr-only"
            tabIndex={-1}
            onChange={(e) => onPick(e.target.files?.[0] ?? null)}
          />
          <Button
            variant="outline"
            icon="camera"
            className="w-full md:hidden"
            onClick={() => cam.current?.click()}
          >
            Take photo
          </Button>
        </>
      ) : null}
      {file ? (
        <p className="flex items-center justify-between gap-2 text-xs text-muted">
          <span className="truncate">
            {file.name} ({formatBytes(file.size)})
          </span>
          {onClear ? (
            <button type="button" onClick={onClear} className="font-bold text-royal underline">
              Remove
            </button>
          ) : null}
        </p>
      ) : null}
    </div>
  );
}
