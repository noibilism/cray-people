'use client';

import { useMemo, useState } from 'react';
import {
  Button,
  Card,
  Chip,
  Drawer,
  EmptyState,
  FilterBar,
  Input,
  KpiGrid,
  Kpi,
  LoadMore,
  PageHeader,
  Select,
  useToast,
} from '@/components/ui';
import { useDebounced } from '@/components/ui/FilterBar';
import { errorMessage } from '@/lib/errors';
import { formatDateTime } from '@/lib/format';
import { useEntities } from '@/features/ops/lookups';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { ConfirmDialog } from '@/components/admin/ops/forms';
import {
  auditActor,
  auditObject,
  auditWhen,
  chainValid,
  diffRows,
  exportAudit,
  useAudit,
  useVerifyChain,
  type AuditRow,
} from '@/features/reports/audit';
import { ReportsNav } from './ReportsNav';

function resultChip(r: string | null | undefined) {
  const t = r ?? '';
  const kind = /fail|denied|error/i.test(t)
    ? 'bad'
    : /review|awaiting|retry|no business/i.test(t)
      ? 'warn'
      : /sensitive/i.test(t)
        ? 'warn'
        : 'neutral';
  return t ? <Chip kind={kind}>{t}</Chip> : null;
}

function Detail({ row }: { row: AuditRow }) {
  const diff = diffRows(row);
  return (
    <div data-testid="audit-diff" className="space-y-4">
      <dl className="grid grid-cols-[110px_1fr] gap-x-3 gap-y-2 text-sm">
        <dt className="font-bold text-muted">When</dt>
        <dd>{formatDateTime(auditWhen(row))}</dd>
        <dt className="font-bold text-muted">Who</dt>
        <dd>{auditActor(row)}</dd>
        <dt className="font-bold text-muted">Action</dt>
        <dd>{row.action}</dd>
        <dt className="font-bold text-muted">Object</dt>
        <dd>{auditObject(row) || '-'}</dd>
        <dt className="font-bold text-muted">Source</dt>
        <dd>{row.ip ?? row.source ?? '-'}</dd>
        {row.reason ? (
          <>
            <dt className="font-bold text-muted">Reason</dt>
            <dd>{row.reason}</dd>
          </>
        ) : null}
        {row.request_id ? (
          <>
            <dt className="font-bold text-muted">Request</dt>
            <dd className="font-mono text-xs">{row.request_id}</dd>
          </>
        ) : null}
      </dl>
      <h3 className="text-sm font-extrabold">Changes</h3>
      {diff.length === 0 ? (
        <p className="text-sm text-muted">No field changes were recorded for this event.</p>
      ) : (
        <table className="w-full text-sm">
          <caption className="sr-only">Before and after values. Sensitive values are masked.</caption>
          <thead>
            <tr className="text-left text-xs text-muted">
              <th scope="col" className="py-1.5 pr-3">
                Field
              </th>
              <th scope="col" className="py-1.5 pr-3">
                Before
              </th>
              <th scope="col" className="py-1.5">
                After
              </th>
            </tr>
          </thead>
          <tbody>
            {diff.map((d) => (
              <tr key={d.field} className="border-t border-soft align-top">
                <td className="py-2 pr-3 font-bold">{d.field}</td>
                <td className="break-all py-2 pr-3 text-bad">{d.before || '-'}</td>
                <td className="break-all py-2 text-good">{d.after || '-'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

export function AuditLogView() {
  const toast = useToast();
  const ents = useEntities();
  const [actor, setActor] = useState('');
  const [action, setAction] = useState('');
  const [object, setObject] = useState('');
  const [entity, setEntity] = useState('');
  const [days, setDays] = useState('30');
  const [sensitive, setSensitive] = useState(false);
  const f = {
    actor: useDebounced(actor, 300),
    action: useDebounced(action, 300),
    object: useDebounced(object, 300),
    entity,
    days,
    sensitive,
  };
  const q = useAudit(f);
  const verify = useVerifyChain();
  const [sel, setSel] = useState<AuditRow | null>(null);
  const [exporting, setExporting] = useState(false);
  const [busy, setBusy] = useState(false);
  const [exportErr, setExportErr] = useState('');
  const rows = useMemo(() => q.data?.pages.flatMap((p) => p.data) ?? [], [q.data]);
  const total = q.data?.pages[0]?.page.total;

  const columns: GridColumn<AuditRow>[] = [
    {
      key: 'when',
      header: 'When',
      cell: (r) => <span className="whitespace-nowrap">{formatDateTime(auditWhen(r))}</span>,
    },
    { key: 'actor', header: 'Who', cell: (r) => <span className="font-bold">{auditActor(r)}</span> },
    { key: 'action', header: 'Action', cell: (r) => r.action },
    { key: 'object', header: 'Object', cell: (r) => auditObject(r) || '-' },
    { key: 'entity', header: 'Entity', cell: (r) => r.entity ?? '-' },
    {
      key: 'source',
      header: 'Source',
      cell: (r) => <span className="font-mono text-xs">{r.ip ?? r.source ?? '-'}</span>,
    },
    {
      key: 'result',
      header: 'Result',
      cell: (r) => (r.sensitive ? <Chip kind="warn">Sensitive</Chip> : resultChip(r.result)),
    },
  ];

  const chain = verify.data;
  return (
    <div data-testid="page-admin-reports-audit-log" className="space-y-6">
      <PageHeader
        title="Audit log"
        description="Every change to pay, bank details, access and exports, with who did it. Entries cannot be edited or deleted."
        actions={
          <>
            <Button
              variant="outline"
              icon="shield"
              data-testid="btn-verify-chain"
              loading={verify.isPending}
              onClick={() =>
                verify.mutate(undefined, {
                  onError: (e) => toast.error('Could not verify the chain', errorMessage(e)),
                })
              }
            >
              Verify chain
            </Button>
            <Button variant="outline" icon="dl" data-testid="btn-export" onClick={() => setExporting(true)}>
              Export log
            </Button>
          </>
        }
      />
      <ReportsNav />
      {chain ? (
        <p
          data-testid="chain-status"
          role="status"
          className={`rounded-xl px-4 py-3 text-sm font-bold ${chainValid(chain) ? 'bg-good-bg text-good' : 'bg-bad-bg text-bad'}`}
        >
          {chainValid(chain)
            ? `Chain verified${chain.checked != null ? `: ${chain.checked.toLocaleString()} entries checked, no tampering found` : ''}`
            : `Chain broken${(chain.broken_at ?? chain.first_broken_id) ? ` at entry ${chain.broken_at ?? chain.first_broken_id}` : ''}. Escalate to your security lead.`}
        </p>
      ) : null}
      <KpiGrid min={180}>
        <Kpi
          label="Events matching filters"
          value={total != null ? total.toLocaleString() : rows.length ? `${rows.length}+` : '0'}
        />
        <Kpi label="Sensitive in view" value={rows.filter((r) => r.sensitive).length} />
        <Kpi
          label="Failed or denied in view"
          value={rows.filter((r) => /fail|denied|error/i.test(r.result ?? '')).length}
        />
      </KpiGrid>
      <Card>
        <FilterBar className="mb-4">
          <Input
            data-testid="field-actor"
            aria-label="Actor"
            placeholder="Who"
            className="w-44"
            value={actor}
            onChange={(e) => setActor(e.target.value)}
          />
          <Input
            data-testid="field-action"
            aria-label="Action"
            placeholder="Action, e.g. login"
            className="w-48"
            value={action}
            onChange={(e) => setAction(e.target.value)}
          />
          <Input
            data-testid="field-object"
            aria-label="Object"
            placeholder="Object"
            className="w-52"
            value={object}
            onChange={(e) => setObject(e.target.value)}
          />
          <Select
            data-testid="filter-entity"
            aria-label="Entity"
            className="w-48"
            value={entity}
            onChange={(e) => setEntity(e.target.value)}
          >
            <option value="">All entities</option>
            {(ents.data ?? []).map((e) => (
              <option key={e.id} value={e.id}>
                {e.name}
              </option>
            ))}
          </Select>
          <Select
            data-testid="filter-period"
            aria-label="Period"
            className="w-40"
            value={days}
            onChange={(e) => setDays(e.target.value)}
          >
            <option value="1">Last 24 hours</option>
            <option value="7">Last 7 days</option>
            <option value="30">Last 30 days</option>
            <option value="90">Last 90 days</option>
            <option value="">All time</option>
          </Select>
          <label className="flex items-center gap-2 text-sm font-bold">
            <input
              type="checkbox"
              data-testid="toggle-sensitive"
              className="h-[18px] w-[18px] accent-royal"
              checked={sensitive}
              onChange={(e) => setSensitive(e.target.checked)}
            />
            Sensitive only
          </label>
        </FilterBar>
        <QueryBoundary query={q}>
          {() =>
            rows.length === 0 ? (
              <div data-testid="list-audit">
                <EmptyState
                  title="No events match"
                  description="Widen the period or clear a filter."
                  icon="shield"
                />
              </div>
            ) : (
              <>
                <DataGrid
                  name="audit"
                  caption="Audit events, newest first. Select a row to see the changes."
                  columns={columns}
                  rows={rows}
                  rowKey={(r) => r.id}
                  minWidth={900}
                  onRowClick={setSel}
                  rowLabel={(r) => `Show changes for ${r.action} by ${auditActor(r)}`}
                  selectedKey={sel?.id ?? null}
                />
                <p className="mt-3 text-xs text-muted">
                  Showing {rows.length.toLocaleString()}
                  {total != null ? ` of ${total.toLocaleString()}` : ''}
                </p>
                <LoadMore
                  hasMore={Boolean(q.hasNextPage)}
                  loading={q.isFetchingNextPage}
                  onLoad={() => void q.fetchNextPage()}
                />
              </>
            )
          }
        </QueryBoundary>
      </Card>
      <Drawer
        open={sel !== null}
        onClose={() => setSel(null)}
        title={sel ? sel.action : 'Event'}
        description="Sensitive values are masked."
      >
        {sel ? <Detail row={sel} /> : null}
      </Drawer>
      <ConfirmDialog
        open={exporting}
        danger={false}
        title="Export the audit log?"
        body="The export includes the events matching the API defaults and is itself written to the audit log, with your name."
        confirmLabel="Export"
        loading={busy}
        error={exportErr}
        onClose={() => {
          setExporting(false);
          setExportErr('');
        }}
        onConfirm={async () => {
          setBusy(true);
          try {
            await exportAudit();
            toast.success('Export started', 'This export has been logged.');
            setExporting(false);
          } catch (e) {
            setExportErr(errorMessage(e));
          } finally {
            setBusy(false);
          }
        }}
      />
    </div>
  );
}
