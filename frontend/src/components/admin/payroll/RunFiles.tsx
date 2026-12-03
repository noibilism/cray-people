'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { useToast } from '@/components/ui/Toast';
import { errorMessage } from '@/lib/errors';
import { fetchRunFile } from '@/features/admin-payroll/hooks';
import { FILE_KINDS, type FileKind } from '@/features/admin-payroll/schemas';
import { downloadBlob } from '@/features/workflow/util';

/** Bank file, payslips and statutory schedules. Downloads go through the API as blobs. */
export function RunFiles({ runId, period, enabled }: { runId: string; period: string; enabled: boolean }) {
  const toast = useToast();
  const [busy, setBusy] = useState<FileKind | null>(null);
  const get = async (kind: FileKind, ext: string) => {
    setBusy(kind);
    try {
      downloadBlob(await fetchRunFile(runId, kind), `${kind}-${period}.${ext}`);
    } catch (e) {
      toast.error('Could not download the file', errorMessage(e));
    } finally {
      setBusy(null);
    }
  };
  return (
    <Panel
      title="Files"
      description={
        enabled ? 'Generated from the calculated run.' : 'Files are available once the run is calculated.'
      }
      headingLevel={3}
    >
      <div data-testid="panel-files" className="grid gap-2">
        {FILE_KINDS.map((f) => (
          <Button
            key={f.key}
            variant="outline"
            size="sm"
            icon="dl"
            className="justify-start"
            data-testid={`btn-file-${f.key}`}
            disabled={!enabled}
            loading={busy === f.key}
            onClick={() => get(f.key, f.ext)}
          >
            {f.label}
          </Button>
        ))}
      </div>
    </Panel>
  );
}
