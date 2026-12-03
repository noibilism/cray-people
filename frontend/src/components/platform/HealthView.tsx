'use client';

import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { Chip, type ChipKind } from '@/components/ui/Chip';
import { ErrorState } from '@/components/ui/EmptyState';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { HBars } from '@/components/charts/HBars';
import { errorMessage } from '@/lib/errors';
import { formatNumber } from '@/lib/format';
import { useHealth } from '@/lib/platform/queries';

function kind(status: string): ChipKind {
  return status === 'ok' || status === 'up' || status === 'healthy'
    ? 'good'
    : status === 'degraded'
      ? 'warn'
      : 'bad';
}

export function HealthView() {
  const q = useHealth();
  if (q.isLoading) return <SkeletonRows rows={4} />;
  if (q.isError || !q.data)
    return (
      <Card>
        <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
      </Card>
    );
  const h = q.data;
  const lag = [...h.job_lag].sort((a, b) => b.job_lag_s - a.job_lag_s).slice(0, 8);
  return (
    <div data-testid="page-platform-health" className="space-y-5">
      <PageHeader
        title="Platform health"
        description="Refreshes every 15 seconds."
        actions={
          h.migrations?.version != null ? (
            <Chip kind={h.migrations.pending ? 'warn' : 'neutral'}>
              Schema {h.migrations.version}
              {h.migrations.pending ? `, ${h.migrations.pending} pending` : ''}
            </Chip>
          ) : h.version ? (
            <Chip kind="neutral">v{h.version}</Chip>
          ) : undefined
        }
      />
      <KpiGrid>
        <Kpi
          label="Database"
          value={<Chip kind={kind(h.db.status)}>{h.db.status}</Chip>}
          sub={h.db.latency_ms != null ? `${h.db.latency_ms} ms round trip` : undefined}
        />
        <Kpi
          label="Job queue"
          value={<Chip kind={kind(h.queue.status)}>{h.queue.status}</Chip>}
          sub={h.queue.depth != null ? `${formatNumber(h.queue.depth)} waiting` : undefined}
        />
        <Kpi
          label="Oldest job"
          value={h.queue.oldest_job_age_s != null ? `${h.queue.oldest_job_age_s}s` : '-'}
          sub="age in queue"
        />
        <Kpi
          label="Failed jobs"
          value={formatNumber(h.job_lag.reduce((a, t) => a + t.failed_jobs, 0))}
          sub="across tenants"
        />
      </KpiGrid>
      <div className="grid gap-5 lg:grid-cols-2">
        <Panel title="Job lag by tenant" description="Seconds behind, slowest first">
          {lag.length === 0 ? (
            <p className="text-sm text-muted">
              {h.queue.status === 'not_configured'
                ? 'The job queue is not configured yet.'
                : 'No tenant jobs reported.'}
            </p>
          ) : (
            <HBars
              rows={lag.map((t) => ({
                name: t.tenant,
                value: t.job_lag_s,
                color: t.job_lag_s > 60 ? '#F76C6C' : '#1E498F',
              }))}
              unit="s"
              max={Math.max(60, ...lag.map((t) => t.job_lag_s))}
              label="Job lag by tenant in seconds"
            />
          )}
        </Panel>
        <Panel title="Per tenant" padded>
          <Table caption="Job lag per tenant" minWidth={360}>
            <THead>
              <tr>
                <Th>Tenant</Th>
                <Th align="right">Lag (s)</Th>
                <Th align="right">Failed</Th>
              </tr>
            </THead>
            <TBody>
              {h.job_lag.map((t) => (
                <Tr key={t.tenant}>
                  <Td className="font-semibold">{t.tenant}</Td>
                  <Td align="right">{t.job_lag_s}</Td>
                  <Td align="right">{t.failed_jobs ? <Chip kind="bad">{t.failed_jobs}</Chip> : 0}</Td>
                </Tr>
              ))}
            </TBody>
          </Table>
        </Panel>
      </div>
    </div>
  );
}
