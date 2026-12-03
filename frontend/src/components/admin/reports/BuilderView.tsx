'use client';

import { useMemo, useState } from 'react';
import { Button, Chip, ErrorState, PageHeader, Panel, Select, Skeleton, useToast } from '@/components/ui';
import { useSession } from '@/lib/auth/context';
import { ApiError, errorMessage } from '@/lib/errors';
import { Fld, TextField, apiErrors, type Errors } from '@/components/admin/ops/forms';
import { Table, TBody, Td, Th, THead, Tr } from '@/components/ui';
import {
  FORMATS,
  isPayColumn,
  usePreview,
  useDatasets,
  useRunReport,
  useSaveDefinition,
  type Definition,
  type DsColumn,
  type FilterRow,
  type Preview,
  type Run,
} from '@/features/reports';
import { ReportsNav } from './ReportsNav';
import { RunResult } from './RunResult';
import { ScheduleDialog } from './ScheduleDialog';

const OPS = [
  { value: 'eq', label: 'is' },
  { value: 'neq', label: 'is not' },
  { value: 'contains', label: 'contains' },
  { value: 'gte', label: 'at least' },
  { value: 'lte', label: 'at most' },
];

function cellText(v: unknown): string {
  if (v === null || v === undefined) return '';
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

function PreviewTable({ p }: { p: Preview }) {
  const cols = p.columns;
  return (
    <Table caption="Report preview" minWidth={520} maxHeight={360}>
      <THead>
        <tr>
          {cols.map((c) => (
            <Th key={c.key}>{c.label ?? c.key}</Th>
          ))}
        </tr>
      </THead>
      <TBody>
        {p.rows.map((r, i) => (
          <Tr key={i} data-testid="row-preview">
            {cols.map((c, j) => (
              <Td key={c.key}>{cellText(Array.isArray(r) ? r[j] : r[c.key])}</Td>
            ))}
          </Tr>
        ))}
      </TBody>
    </Table>
  );
}

export function BuilderView() {
  const ds = useDatasets();
  const { can } = useSession();
  const canPay = can('payroll:read');
  const toast = useToast();
  const preview = usePreview();
  const save = useSaveDefinition();
  const run = useRunReport();

  const [name, setName] = useState('');
  const [dataset, setDataset] = useState('');
  const [cols, setCols] = useState<string[]>([]);
  const [filters, setFilters] = useState<FilterRow[]>([]);
  const [groupBy, setGroupBy] = useState('');
  const [sortBy, setSortBy] = useState('');
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc');
  const [fmts, setFmts] = useState<string[]>(['xlsx', 'csv']);
  const [errors, setErrors] = useState<Errors>({});
  const [savedId, setSavedId] = useState<string | null>(null);
  const [scheduling, setScheduling] = useState(false);
  const [result, setResult] = useState<Run | null>(null);

  const current = ds.data?.find((d) => d.id === dataset);
  const available: DsColumn[] = useMemo(
    () => (current?.columns ?? []).filter((c) => canPay || !isPayColumn(c)),
    [current, canPay],
  );
  const hiddenPay = (current?.columns.length ?? 0) - available.length;

  function definition(): Definition {
    return {
      dataset,
      columns: cols,
      filters: filters
        .filter((f) => f.column && f.value.trim() !== '')
        .map((f) => ({ ...f, value: f.value.trim() })),
      ...(groupBy ? { group_by: groupBy } : {}),
      ...(sortBy ? { sort_by: sortBy, sort_dir: sortDir } : {}),
      formats: fmts,
    };
  }
  function validate(needName: boolean): boolean {
    const e: Errors = {};
    if (!dataset) e.dataset = 'Choose the data first';
    if (dataset && cols.length === 0) e.columns = 'Pick at least one column';
    if (needName && !name.trim()) e.name = 'Name the report to save it';
    setErrors(e);
    return Object.keys(e).length === 0;
  }
  function invalidate() {
    setSavedId(null);
  }
  function onApiError(e: unknown, title: string) {
    const a = apiErrors(e);
    setErrors(a.fields);
    toast.error(title, a.form || Object.values(a.fields)[0]);
  }
  async function ensureSaved(): Promise<string | null> {
    if (savedId) return savedId;
    if (!validate(true)) return null;
    try {
      const r = await save.mutateAsync({ name: name.trim(), definition: definition() });
      setSavedId(r.id);
      toast.success('Saved to the library', name.trim());
      return r.id;
    } catch (e) {
      onApiError(e, 'Could not save the report');
      return null;
    }
  }

  function toggleCol(key: string, on: boolean) {
    invalidate();
    setCols(on ? [...cols, key] : cols.filter((c) => c !== key));
  }

  return (
    <div data-testid="page-admin-reports-builder" className="space-y-6">
      <PageHeader
        title="Report builder"
        description="Pick the data, shape it, then run, save or schedule it."
      />
      <ReportsNav />
      {ds.isPending ? (
        <Skeleton className="h-64" />
      ) : ds.isError ? (
        <ErrorState
          message={errorMessage(ds.error)}
          requestId={ds.error instanceof ApiError ? ds.error.requestId : undefined}
          onRetry={() => void ds.refetch()}
        />
      ) : (
        <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
          <div className="space-y-5">
            <Panel title="1. Choose data">
              <div className="space-y-4">
                <TextField
                  name="name"
                  label="Report name"
                  value={name}
                  onChange={(v) => {
                    setName(v);
                    invalidate();
                  }}
                  error={errors.name}
                  placeholder="Payroll by department"
                />
                <Fld name="dataset" label="Dataset" error={errors.dataset} required>
                  {(p) => (
                    <Select
                      {...p}
                      value={dataset}
                      onChange={(e) => {
                        setDataset(e.target.value);
                        setCols([]);
                        setFilters([]);
                        setGroupBy('');
                        setSortBy('');
                        invalidate();
                      }}
                    >
                      <option value="">Choose a dataset</option>
                      {ds.data.map((d) => (
                        <option key={d.id} value={d.id}>
                          {d.label ?? d.name ?? d.id}
                        </option>
                      ))}
                    </Select>
                  )}
                </Fld>
              </div>
            </Panel>

            <Panel
              title="2. Choose columns"
              description={cols.length ? `${cols.length} selected` : undefined}
            >
              {!dataset ? (
                <p className="text-sm text-muted">Choose a dataset to see its columns.</p>
              ) : (
                <>
                  <fieldset>
                    <legend className="sr-only">Columns</legend>
                    <div className="grid gap-2 sm:grid-cols-2">
                      {available.map((c) => (
                        <label key={c.key} className="flex items-center gap-2.5 text-sm font-semibold">
                          <input
                            type="checkbox"
                            data-testid="column-option"
                            className="h-[18px] w-[18px] accent-royal"
                            checked={cols.includes(c.key)}
                            onChange={(e) => toggleCol(c.key, e.target.checked)}
                          />
                          {c.label}
                        </label>
                      ))}
                    </div>
                  </fieldset>
                  {errors.columns ? (
                    <p
                      role="alert"
                      data-testid="error-columns"
                      className="mt-2 text-xs font-semibold text-bad"
                    >
                      {errors.columns}
                    </p>
                  ) : null}
                </>
              )}
              <p
                data-testid="pay-columns-notice"
                className="mt-4 rounded-xl bg-cream px-3 py-2 text-[13px] text-navy"
              >
                {canPay
                  ? 'Pay columns are included because you hold the Payroll viewer role. Every export is logged.'
                  : `Pay columns need the Payroll viewer role. Salary and bank fields are masked for anyone without it, and every export is logged.${hiddenPay > 0 ? ` ${hiddenPay} hidden here.` : ''}`}
              </p>
            </Panel>

            <Panel
              title="3. Filter"
              actions={
                <Button
                  size="sm"
                  variant="outline"
                  icon="plus"
                  data-testid="btn-add-filter"
                  disabled={!dataset}
                  onClick={() => {
                    setFilters([...filters, { column: available[0]?.key ?? '', op: 'eq', value: '' }]);
                    invalidate();
                  }}
                >
                  Add filter
                </Button>
              }
            >
              {filters.length === 0 ? (
                <p className="text-sm text-muted">No filters. The report includes every row you can see.</p>
              ) : (
                <ul className="space-y-3">
                  {filters.map((f, i) => (
                    <li
                      key={i}
                      data-testid="filter-row"
                      className="grid gap-2 sm:grid-cols-[1fr_130px_1fr_auto] sm:items-end"
                    >
                      <Fld name="filter-column" label="Column">
                        {(p) => (
                          <Select
                            {...p}
                            value={f.column}
                            onChange={(e) => {
                              setFilters(
                                filters.map((x, j) => (j === i ? { ...x, column: e.target.value } : x)),
                              );
                              invalidate();
                            }}
                          >
                            {available.map((c) => (
                              <option key={c.key} value={c.key}>
                                {c.label}
                              </option>
                            ))}
                          </Select>
                        )}
                      </Fld>
                      <Fld name="filter-op" label="Condition">
                        {(p) => (
                          <Select
                            {...p}
                            value={f.op}
                            onChange={(e) => {
                              setFilters(filters.map((x, j) => (j === i ? { ...x, op: e.target.value } : x)));
                              invalidate();
                            }}
                          >
                            {OPS.map((o) => (
                              <option key={o.value} value={o.value}>
                                {o.label}
                              </option>
                            ))}
                          </Select>
                        )}
                      </Fld>
                      <TextField
                        name="filter-value"
                        label="Value"
                        value={f.value}
                        onChange={(v) => {
                          setFilters(filters.map((x, j) => (j === i ? { ...x, value: v } : x)));
                          invalidate();
                        }}
                      />
                      <Button
                        size="sm"
                        variant="ghost"
                        aria-label={`Remove filter ${i + 1}`}
                        onClick={() => {
                          setFilters(filters.filter((_, j) => j !== i));
                          invalidate();
                        }}
                      >
                        Remove
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </Panel>

            <Panel title="4. Group and sort">
              <div className="grid gap-4 sm:grid-cols-3">
                <Fld name="group-by" label="Group by">
                  {(p) => (
                    <Select
                      {...p}
                      value={groupBy}
                      disabled={!dataset}
                      onChange={(e) => {
                        setGroupBy(e.target.value);
                        invalidate();
                      }}
                    >
                      <option value="">No grouping</option>
                      {available.map((c) => (
                        <option key={c.key} value={c.key}>
                          {c.label}
                        </option>
                      ))}
                    </Select>
                  )}
                </Fld>
                <Fld name="sort" label="Sort by">
                  {(p) => (
                    <Select
                      {...p}
                      value={sortBy}
                      disabled={!dataset}
                      onChange={(e) => {
                        setSortBy(e.target.value);
                        invalidate();
                      }}
                    >
                      <option value="">Default order</option>
                      {available.map((c) => (
                        <option key={c.key} value={c.key}>
                          {c.label}
                        </option>
                      ))}
                    </Select>
                  )}
                </Fld>
                <Fld name="sort-dir" label="Direction">
                  {(p) => (
                    <Select
                      {...p}
                      value={sortDir}
                      onChange={(e) => setSortDir(e.target.value as 'asc' | 'desc')}
                    >
                      <option value="desc">High to low</option>
                      <option value="asc">Low to high</option>
                    </Select>
                  )}
                </Fld>
              </div>
            </Panel>
          </div>

          <div className="space-y-5">
            <Panel
              title="Preview"
              description={
                preview.data
                  ? `First ${preview.data.rows.length} rows${preview.data.total ? ` of ${preview.data.total}` : ''}`
                  : undefined
              }
              actions={
                <Button
                  data-testid="btn-preview"
                  loading={preview.isPending}
                  onClick={() => {
                    if (!validate(false)) return;
                    preview.mutate(definition(), {
                      onError: (e) => onApiError(e, 'Could not build the preview'),
                    });
                  }}
                >
                  Preview
                </Button>
              }
            >
              {preview.isError ? (
                <ErrorState
                  title="Preview failed"
                  message={errorMessage(preview.error)}
                  onRetry={() => preview.mutate(definition())}
                />
              ) : preview.data ? (
                preview.data.rows.length === 0 ? (
                  <p className="py-8 text-center text-sm text-muted">No rows match these filters.</p>
                ) : (
                  <PreviewTable p={preview.data} />
                )
              ) : (
                <p className="py-8 text-center text-sm text-muted">
                  Choose data and columns, then select Preview to see the first rows.
                </p>
              )}
            </Panel>

            <Panel title="Output and sharing">
              <fieldset className="mb-4 flex flex-wrap gap-4">
                <legend className="sr-only">Formats</legend>
                {FORMATS.map((f) => (
                  <label key={f} className="flex items-center gap-2 text-sm font-bold">
                    <input
                      type="checkbox"
                      className="h-[18px] w-[18px] accent-royal"
                      data-testid={`format-${f}`}
                      checked={fmts.includes(f)}
                      onChange={(e) => setFmts(e.target.checked ? [...fmts, f] : fmts.filter((x) => x !== f))}
                    />
                    {f.toUpperCase()}
                  </label>
                ))}
              </fieldset>
              <div className="flex flex-wrap gap-2.5">
                <Button
                  variant="outline"
                  data-testid="btn-run-now"
                  loading={run.isPending}
                  onClick={() => {
                    if (!validate(false)) return;
                    run.mutate(
                      { definition: definition() },
                      {
                        onSuccess: (r) => setResult({ ...r, name: name.trim() || 'Custom report' }),
                        onError: (e) => onApiError(e, 'Could not run the report'),
                      },
                    );
                  }}
                >
                  Run now
                </Button>
                <Button
                  data-testid="btn-save-report"
                  loading={save.isPending}
                  onClick={() => void ensureSaved()}
                >
                  Save to library
                </Button>
                <Button
                  variant="outline"
                  data-testid="btn-schedule"
                  onClick={async () => {
                    if (!validate(true)) return;
                    if (await ensureSaved()) setScheduling(true);
                  }}
                >
                  Schedule
                </Button>
              </div>
              <p className="mt-3 text-xs text-muted">
                Every run is written to the audit log. Scheduled links expire after 7 days.
              </p>
              <div className="mt-3 flex items-center gap-2 text-xs text-muted">
                <Chip kind={canPay ? 'good' : 'neutral'}>
                  {canPay ? 'Pay columns allowed' : 'Pay columns masked'}
                </Chip>
              </div>
            </Panel>
            {result ? <RunResult run={result} formats={fmts} /> : null}
          </div>
        </div>
      )}
      <ScheduleDialog
        open={scheduling}
        onClose={() => setScheduling(false)}
        target={{ definition_id: savedId ?? undefined, name: name.trim() || 'Custom report' }}
      />
    </div>
  );
}
