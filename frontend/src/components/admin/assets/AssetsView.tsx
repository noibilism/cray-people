'use client';

import { useState } from 'react';
import {
  Button,
  Card,
  Kpi,
  KpiGrid,
  PageHeader,
  Pagination,
  Progress,
  Select,
  useToast,
  FilterBar,
} from '@/components/ui';
import { useDebounced } from '@/components/ui/FilterBar';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { TabBar, TabPanel } from '@/components/admin/ops/TabBar';
import { SearchBox } from '@/components/admin/ops/SearchBox';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import {
  ConfirmDialog,
  FormModal,
  SelectField,
  TextField,
  apiErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import { PersonPicker } from '@/components/admin/ops/pickers';
import { resolvePerson, type PersonRef } from '@/features/ops/lookups';
import {
  ASSET_TYPES,
  assetStatusMap,
  assigneeOf,
  useAssetMutations,
  useAssets,
  useStocktakes,
  useUnreturned,
  type Asset,
  type Stocktake,
  type Unreturned,
} from '@/features/assets';

function AddAssetDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { create } = useAssetMutations();
  const toast = useToast();
  const blank = { asset_tag: '', model: '', serial: '', type: 'laptop', condition: 'new', location: '' };
  const [v, setV] = useState(blank);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setV(blank);
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    const errs: Errors = {};
    if (!v.asset_tag.trim()) errs.asset_tag = 'Enter the asset tag';
    else if (!/^[A-Za-z0-9._-]{2,40}$/.test(v.asset_tag.trim()))
      errs.asset_tag = 'Use letters, numbers, dots, dashes or underscores';
    if (!v.model.trim()) errs.model = 'Enter the model';
    setErrors(errs);
    if (Object.keys(errs).length) return;
    create.mutate(
      {
        ...v,
        asset_tag: v.asset_tag.trim(),
        model: v.model.trim(),
        serial: v.serial.trim(),
        location: v.location.trim(),
      },
      {
        onSuccess: () => {
          toast.success('Device added', v.asset_tag.trim());
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setErrors(a.fields);
          setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="asset"
      title="Add device"
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel="Add device"
      loading={create.isPending}
      formError={formError}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          name="asset_tag"
          label="Device tag"
          required
          value={v.asset_tag}
          onChange={(asset_tag) => setV({ ...v, asset_tag })}
          error={errors.asset_tag}
          placeholder="CRY-LT-0451"
        />
        <SelectField
          name="type"
          label="Type"
          value={v.type}
          onChange={(type) => setV({ ...v, type })}
          options={ASSET_TYPES}
          error={errors.type}
        />
      </div>
      <TextField
        name="model"
        label="Model"
        required
        value={v.model}
        onChange={(model) => setV({ ...v, model })}
        error={errors.model}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          name="serial"
          label="Serial number"
          value={v.serial}
          onChange={(serial) => setV({ ...v, serial })}
          error={errors.serial}
        />
        <SelectField
          name="condition"
          label="Condition"
          value={v.condition}
          onChange={(condition) => setV({ ...v, condition })}
          options={[
            { value: 'new', label: 'New' },
            { value: 'good', label: 'Good' },
            { value: 'fair', label: 'Fair' },
            { value: 'damaged', label: 'Damaged' },
          ]}
        />
      </div>
      <TextField
        name="location"
        label="Location"
        value={v.location}
        onChange={(location) => setV({ ...v, location })}
        placeholder="Stock, Lagos office"
      />
    </FormModal>
  );
}

function AssignDialog({ asset, onClose }: { asset: Asset | null; onClose: () => void }) {
  const { assign } = useAssetMutations();
  const toast = useToast();
  const [text, setText] = useState('');
  const [picked, setPicked] = useState<PersonRef | null>(null);
  const [error, setError] = useState<string | undefined>();
  const [formError, setFormError] = useState('');
  const [busy, setBusy] = useState(false);
  function close() {
    setText('');
    setPicked(null);
    setError(undefined);
    setFormError('');
    onClose();
  }
  async function submit() {
    if (!asset) return;
    setBusy(true);
    const r = await resolvePerson(text, picked).catch(() => ({ error: 'Could not look up that person' }));
    setBusy(false);
    if ('error' in r) return setError(r.error);
    setError(undefined);
    assign.mutate(
      { id: asset.id, employee_id: r.person.id },
      {
        onSuccess: () => {
          toast.success('Device assigned', `${asset.asset_tag} to ${r.person.name}`);
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setError(a.fields.employee_id ?? a.fields.employee);
          setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="assign-asset"
      title={`Assign ${asset?.asset_tag ?? 'device'}`}
      description="They get an email to accept the device and its terms. Unaccepted after 7 days goes to their manager."
      open={asset !== null}
      onClose={close}
      onSubmit={() => void submit()}
      submitLabel="Assign and notify"
      loading={assign.isPending || busy}
      formError={formError}
    >
      <PersonPicker
        name="employee"
        label="Assign to"
        required
        value={text}
        onChange={setText}
        onPick={setPicked}
        error={error}
      />
    </FormModal>
  );
}

function Register() {
  const [q, setQ] = useState('');
  const [status, setStatus] = useState('');
  const [page, setPage] = useState(1);
  const dq = useDebounced(q, 300);
  const res = useAssets({ q: dq, status, page, limit: 25 });
  const m = useAssetMutations();
  const toast = useToast();
  const [assigning, setAssigning] = useState<Asset | null>(null);
  const [returning, setReturning] = useState<Asset | null>(null);
  const [retiring, setRetiring] = useState<Asset | null>(null);
  const [err, setErr] = useState('');

  const columns: GridColumn<Asset>[] = [
    {
      key: 'tag',
      header: 'Tag',
      cell: (a) => <span className="font-mono text-[13px] font-bold">{a.asset_tag}</span>,
    },
    {
      key: 'device',
      header: 'Device',
      cell: (a) => (
        <div>
          <p className="font-bold">{a.model}</p>
          <p className="text-xs capitalize text-muted">{[a.type, a.serial].filter(Boolean).join(' · ')}</p>
        </div>
      ),
    },
    {
      key: 'assignee',
      header: 'Assigned to',
      cell: (a) => assigneeOf(a) || <span className="text-muted">{a.location ?? '-'}</span>,
    },
    {
      key: 'condition',
      header: 'Condition',
      cell: (a) => <span className="capitalize">{a.condition ?? '-'}</span>,
    },
    {
      key: 'status',
      header: 'Status',
      cell: (a) => <StatusChip thing="asset" status={a.status} map={assetStatusMap} />,
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (a) => (
        <Can permission="assets:manage">
          <div className="flex justify-end gap-2">
            {a.status === 'in_stock' || a.status === 'available' ? (
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-assign"
                aria-label={`Assign ${a.asset_tag}`}
                onClick={() => setAssigning(a)}
              >
                Assign
              </Button>
            ) : null}
            {a.status === 'assigned' || a.status === 'in_use' || a.status === 'ack_pending' ? (
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-return"
                aria-label={`Return ${a.asset_tag}`}
                onClick={() => setReturning(a)}
              >
                Return
              </Button>
            ) : null}
            {a.status !== 'retired' ? (
              <Button
                size="sm"
                variant="ghost"
                data-testid="btn-retire"
                aria-label={`Retire ${a.asset_tag}`}
                onClick={() => setRetiring(a)}
              >
                Retire
              </Button>
            ) : null}
          </div>
        </Can>
      ),
    },
  ];

  const s = res.data?.summary;
  const total = res.data?.page.total ?? res.data?.data.length ?? 0;
  return (
    <div className="space-y-5">
      <KpiGrid min={170}>
        <Kpi label="Total devices" value={s?.total ?? total} />
        <Kpi label="Assigned" value={s?.assigned ?? '-'} />
        <Kpi label="In repair" value={s?.in_repair ?? '-'} />
        <Kpi label="Acknowledgements pending" value={s?.ack_pending ?? '-'} />
      </KpiGrid>
      <FilterBar>
        <SearchBox
          name="assets"
          value={q}
          onChange={(v) => {
            setQ(v);
            setPage(1);
          }}
          placeholder="Search tag, model or person"
          label="Search devices"
        />
        <Select
          data-testid="filter-status"
          aria-label="Filter by status"
          className="w-48"
          value={status}
          onChange={(e) => {
            setStatus(e.target.value);
            setPage(1);
          }}
        >
          <option value="">Any status</option>
          <option value="in_stock">In stock</option>
          <option value="assigned">Assigned</option>
          <option value="repair">In repair</option>
          <option value="retired">Retired</option>
        </Select>
      </FilterBar>
      <QueryBoundary
        query={res}
        isEmpty={(d) => d.data.length === 0}
        empty={{
          title: 'No devices found',
          description: 'Add a device or change the filters.',
          icon: 'laptop',
        }}
      >
        {(d) => (
          <>
            <DataGrid
              name="assets"
              caption="Device register"
              columns={columns}
              rows={d.data}
              rowKey={(r) => r.id}
              minWidth={820}
            />
            <Pagination page={page} pageSize={25} total={d.page.total ?? d.data.length} onChange={setPage} />
          </>
        )}
      </QueryBoundary>
      <AssignDialog asset={assigning} onClose={() => setAssigning(null)} />
      <ConfirmDialog
        open={returning !== null}
        title="Mark this device as returned?"
        body={
          <>
            {returning?.asset_tag} goes back into stock and{' '}
            {assigneeOf(returning ?? ({} as Asset)) || 'the holder'} is no longer responsible for it.
          </>
        }
        confirmLabel="Mark returned"
        danger={false}
        loading={m.ret.isPending}
        error={err}
        onClose={() => {
          setReturning(null);
          setErr('');
        }}
        onConfirm={() =>
          returning &&
          m.ret.mutate(
            { id: returning.id },
            {
              onSuccess: () => {
                toast.success('Device returned', returning.asset_tag);
                setReturning(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          )
        }
      />
      <ConfirmDialog
        open={retiring !== null}
        title="Retire this device?"
        body={<>{retiring?.asset_tag} is removed from stock and cannot be assigned again.</>}
        confirmLabel="Retire device"
        loading={m.retire.isPending}
        error={err}
        onClose={() => {
          setRetiring(null);
          setErr('');
        }}
        onConfirm={() =>
          retiring &&
          m.retire.mutate(
            { id: retiring.id, reason: 'retired from the register' },
            {
              onSuccess: () => {
                toast.success('Device retired', retiring.asset_tag);
                setRetiring(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          )
        }
      />
    </div>
  );
}

function UnreturnedTab() {
  const q = useUnreturned();
  const columns: GridColumn<Unreturned>[] = [
    {
      key: 'person',
      header: 'Person',
      cell: (u) => <span className="font-bold">{u.person ?? u.name ?? '-'}</span>,
    },
    { key: 'department', header: 'Department', cell: (u) => u.department_path ?? u.department ?? '-' },
    {
      key: 'devices',
      header: 'Devices not returned',
      cell: (u) => (u.devices?.length ? u.devices.join(', ') : `${u.device_count ?? 0} devices`),
    },
    { key: 'left', header: 'Left', cell: (u) => formatDate(u.left_on) },
  ];
  return (
    <QueryBoundary
      query={q}
      isEmpty={(d) => d.length === 0}
      empty={{
        title: 'Nothing outstanding',
        description: 'Every device from leavers has been returned.',
        icon: 'check',
      }}
    >
      {(rows) => (
        <DataGrid
          name="unreturned"
          caption="Unreturned devices"
          columns={columns}
          rows={rows}
          rowKey={(r) => r.id}
          minWidth={560}
        />
      )}
    </QueryBoundary>
  );
}

function StocktakeCount({ st, onClose }: { st: Stocktake | null; onClose: () => void }) {
  const { scan, complete } = useAssetMutations();
  const toast = useToast();
  const [tag, setTag] = useState('');
  const [error, setError] = useState<string | undefined>();
  const [last, setLast] = useState('');
  const [confirming, setConfirming] = useState(false);
  function close() {
    setTag('');
    setError(undefined);
    setLast('');
    onClose();
  }
  function submit() {
    if (!st) return;
    if (!tag.trim()) return setError('Scan or type a device tag');
    scan.mutate(
      { id: st.id, asset_tag: tag.trim() },
      {
        onSuccess: () => {
          setLast(`Counted ${tag.trim()}`);
          setTag('');
          setError(undefined);
        },
        onError: (e) => setError(errorMessage(e)),
      },
    );
  }
  return (
    <>
      <FormModal
        name="stocktake-count"
        title={`Count: ${st?.name ?? 'stocktake'}`}
        description="Scan each device tag, or type it and press Enter. Missing items are flagged to the owner."
        open={st !== null && !confirming}
        onClose={close}
        onSubmit={submit}
        submitLabel="Record"
        loading={scan.isPending}
      >
        <TextField
          name="asset_tag"
          label="Device tag"
          value={tag}
          onChange={setTag}
          error={error}
          autoComplete="off"
        />
        {last ? (
          <p role="status" className="text-sm font-semibold text-good">
            {last}
          </p>
        ) : null}
        <Button variant="outline" data-testid="btn-complete-stocktake" onClick={() => setConfirming(true)}>
          Finish count
        </Button>
      </FormModal>
      <ConfirmDialog
        open={confirming}
        title="Finish this stocktake?"
        body="Devices not counted are marked missing and the owner is notified. You cannot add more counts afterwards."
        confirmLabel="Finish stocktake"
        loading={complete.isPending}
        onClose={() => setConfirming(false)}
        onConfirm={() =>
          st &&
          complete.mutate(
            { id: st.id },
            {
              onSuccess: () => {
                toast.success('Stocktake finished', st.name ?? '');
                setConfirming(false);
                close();
              },
              onError: (e) => toast.error('Could not finish the stocktake', errorMessage(e)),
            },
          )
        }
      />
    </>
  );
}

function StocktakeTab() {
  const q = useStocktakes();
  const { startStocktake } = useAssetMutations();
  const toast = useToast();
  const [counting, setCounting] = useState<Stocktake | null>(null);
  const columns: GridColumn<Stocktake>[] = [
    { key: 'name', header: 'Stocktake', cell: (s) => <span className="font-bold">{s.name ?? s.id}</span> },
    { key: 'due', header: 'Due', cell: (s) => formatDate(s.due_date ?? s.started_at) },
    {
      key: 'progress',
      header: 'Counted',
      className: 'w-56',
      cell: (s) =>
        s.expected ? (
          <div className="flex items-center gap-2">
            <Progress
              label={`${s.name ?? 'Stocktake'} progress`}
              value={s.counted ?? 0}
              max={s.expected}
              className="max-w-[110px]"
            />
            <span className="text-xs font-bold">
              {s.counted ?? 0} of {s.expected}
            </span>
          </div>
        ) : (
          (s.counted ?? 0)
        ),
    },
    {
      key: 'status',
      header: 'Status',
      cell: (s) => (
        <StatusChip
          thing="stocktake"
          status={s.status}
          map={{
            in_progress: { label: 'In progress', kind: 'warn' },
            open: { label: 'In progress', kind: 'warn' },
            completed: { label: 'Completed', kind: 'good' },
          }}
        />
      ),
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (s) =>
        s.status !== 'completed' ? (
          <Can permission="assets:manage">
            <Button size="sm" variant="outline" data-testid="btn-count" onClick={() => setCounting(s)}>
              Continue count
            </Button>
          </Can>
        ) : null,
    },
  ];
  return (
    <div className="space-y-4">
      <div className="flex justify-end">
        <Can permission="assets:manage">
          <Button
            icon="plus"
            data-testid="btn-start-stocktake"
            loading={startStocktake.isPending}
            onClick={() =>
              startStocktake.mutate(
                {
                  name: `Stocktake ${new Date().toLocaleDateString('en-GB', { month: 'short', year: 'numeric', timeZone: 'Africa/Lagos' })}`,
                },
                {
                  onSuccess: () => toast.success('Stocktake started', 'Scan device tags to count them.'),
                  onError: (e) => toast.error('Could not start a stocktake', errorMessage(e)),
                },
              )
            }
          >
            Start stocktake
          </Button>
        </Can>
      </div>
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'No stocktakes yet',
          description: 'Start one to count every device against the register.',
          icon: 'check',
        }}
      >
        {(rows) => (
          <DataGrid
            name="stocktakes"
            caption="Stocktakes"
            columns={columns}
            rows={rows}
            rowKey={(r) => r.id}
            minWidth={600}
          />
        )}
      </QueryBoundary>
      <StocktakeCount st={counting} onClose={() => setCounting(null)} />
    </div>
  );
}

export function AssetsView() {
  const [tab, setTab] = useState('register');
  const [adding, setAdding] = useState(false);
  return (
    <div data-testid="page-admin-assets" className="space-y-6">
      <PageHeader
        title="Assets"
        description="Devices across the group."
        actions={
          <Can permission="assets:manage">
            <Button icon="plus" data-testid="btn-add-asset" onClick={() => setAdding(true)}>
              Add device
            </Button>
          </Can>
        }
      />
      <Card padded={false}>
        <div className="px-4 pt-2">
          <TabBar
            idPrefix="assets"
            label="Asset sections"
            active={tab}
            onChange={setTab}
            tabs={[
              { key: 'register', label: 'Device register' },
              { key: 'unreturned', label: 'Unreturned' },
              { key: 'stocktake', label: 'Stocktake' },
            ]}
          />
        </div>
        <div className="p-6">
          <TabPanel idPrefix="assets" name="register" active={tab}>
            <Register />
          </TabPanel>
          <TabPanel idPrefix="assets" name="unreturned" active={tab}>
            <UnreturnedTab />
          </TabPanel>
          <TabPanel idPrefix="assets" name="stocktake" active={tab}>
            <StocktakeTab />
          </TabPanel>
        </div>
      </Card>
      <AddAssetDialog open={adding} onClose={() => setAdding(false)} />
    </div>
  );
}
