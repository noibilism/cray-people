'use client';

import { useState } from 'react';
import { Button, Panel, useToast } from '@/components/ui';
import { errorMessage } from '@/lib/errors';
import { formatDateTime } from '@/lib/format';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { downloadRun, runStatusMap, type Run } from '@/features/reports';

/** Result of a run with download buttons (`btn-export-csv|xlsx|pdf`). Exports are audited by the API. */
export function RunResult({ run, formats }: { run: Run; formats?: string[] | undefined }) {
  const toast = useToast();
  const [busy, setBusy] = useState<string | null>(null);
  const fmts = (
    formats && formats.length ? formats : run.formats.length ? run.formats : ['csv', 'xlsx', 'pdf']
  ).map((f) => f.toLowerCase());
  const ready = run.status !== 'queued' && run.status !== 'running' && run.status !== 'failed';
  async function get(fmt: string) {
    if (!ready) return toast.info('Still preparing', 'It will appear under recent exports when it is ready.');
    setBusy(fmt);
    try {
      await downloadRun(run, fmt);
      toast.success('Download started', `${run.name}.${fmt}`);
    } catch (e) {
      toast.error('Could not download', errorMessage(e));
    } finally {
      setBusy(null);
    }
  }
  return (
    <div data-testid="run-result">
      <Panel
        title={run.name}
        description={run.at ? `Run ${formatDateTime(run.at)}` : undefined}
        actions={<StatusChip thing="report-run" status={run.status} map={runStatusMap} />}
      >
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-muted">
            {run.status === 'failed'
              ? 'This run failed. Try again, or contact support with the reference in the notification.'
              : ready
                ? `${run.rowCount != null ? `${run.rowCount.toLocaleString()} rows. ` : ''}Choose a format to download.`
                : 'Large reports are prepared in the background. You will find it under recent exports.'}
          </p>
          <div className="ml-auto flex flex-wrap gap-2">
            {fmts.map((f) => (
              <Button
                key={f}
                size="sm"
                variant="outline"
                icon="dl"
                data-testid={`btn-export-${f}`}
                loading={busy === f}
                onClick={() => void get(f)}
              >
                {f.toUpperCase()}
              </Button>
            ))}
          </div>
        </div>
      </Panel>
    </div>
  );
}
