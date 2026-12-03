'use client';

import { useState } from 'react';
import { z } from 'zod';
import { Button, Card, Drawer, FilterBar, PageHeader, Progress, Select, useToast } from '@/components/ui';
import { useDebounced } from '@/components/ui/FilterBar';
import { Can } from '@/lib/auth/context';
import { formatDate, formatDateTime } from '@/lib/format';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import { SearchBox } from '@/components/admin/ops/SearchBox';
import { TabBar, TabPanel } from '@/components/admin/ops/TabBar';
import {
  CheckField,
  FormModal,
  TextField,
  TextareaField,
  apiErrors,
  zodErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import { FileInput } from '@/components/admin/ops/FileInput';
import { POLICY_FILE_RULE } from '@/features/ops/files';
import {
  policyStatusMap,
  useAcknowledgements,
  usePolicies,
  usePolicy,
  usePolicyMutations,
  versionLabel,
  type Policy,
} from '@/features/policies';

const form = z.object({
  title: z.string().trim().min(1, 'Enter a title').max(200),
  body: z.string().max(100_000),
  owner: z.string().max(120),
  category: z.string().max(80),
});

function PolicyDialog({
  open,
  policy,
  onClose,
}: {
  open: boolean;
  policy?: Policy | undefined;
  onClose: () => void;
}) {
  const { create, update } = usePolicyMutations();
  const toast = useToast();
  const editing = Boolean(policy);
  const init = () => ({
    title: policy?.title ?? '',
    body: policy?.body ?? '',
    owner: policy?.owner ?? '',
    category: policy?.category ?? '',
    ack: policy?.requires_acknowledgement ?? true,
    publish: false,
    note: '',
  });
  const [v, setV] = useState(init);
  const [file, setFile] = useState<File | null>(null);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setV(init());
    setFile(null);
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    const r = form.safeParse(v);
    if (!r.success) return setErrors(zodErrors(r.error));
    const input = {
      title: r.data.title,
      body: r.data.body,
      owner: r.data.owner,
      category: r.data.category,
      requires_acknowledgement: v.ack,
      publish: v.publish,
      ...(editing ? { change_note: v.note } : {}),
    };
    const opts = {
      onSuccess: () => {
        toast.success(editing ? 'Policy updated' : 'Policy created', r.data.title);
        close();
      },
      onError: (e: unknown) => {
        const a = apiErrors(e);
        setErrors(a.fields);
        setFormError(a.form);
      },
    };
    if (policy) update.mutate({ id: policy.id, input, file }, opts);
    else create.mutate({ input, file }, opts);
  }
  return (
    <FormModal
      name="policy"
      title={editing ? `Edit ${policy?.title}` : 'New policy'}
      description={editing ? 'Publishing creates a new version. Earlier versions stay on record.' : undefined}
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel={
        editing ? (v.publish ? 'Publish new version' : 'Save changes') : v.publish ? 'Publish' : 'Save draft'
      }
      loading={create.isPending || update.isPending}
      formError={formError}
    >
      <TextField
        name="title"
        label="Title"
        required
        value={v.title}
        onChange={(title) => setV({ ...v, title })}
        error={errors.title}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          name="owner"
          label="Owner"
          value={v.owner}
          onChange={(owner) => setV({ ...v, owner })}
          placeholder="Compliance"
          error={errors.owner}
        />
        <TextField
          name="category"
          label="Category"
          value={v.category}
          onChange={(category) => setV({ ...v, category })}
          error={errors.category}
        />
      </div>
      <TextareaField
        name="body"
        label="Policy text"
        rows={8}
        value={v.body}
        onChange={(body) => setV({ ...v, body })}
        error={errors.body}
        hint="Plain text. Attach a PDF or DOCX below if the policy is a document."
      />
      <FileInput
        name="file"
        label="Attachment"
        rule={POLICY_FILE_RULE}
        hint={POLICY_FILE_RULE.label}
        file={file}
        onFile={setFile}
        error={errors.file}
        onError={(m) => setErrors((p) => ({ ...p, file: m ?? '' }))}
      />
      {editing ? (
        <TextField
          name="change_note"
          label="What changed"
          value={v.note}
          onChange={(note) => setV({ ...v, note })}
        />
      ) : null}
      <CheckField
        name="requires_acknowledgement"
        label="Employees must acknowledge this policy"
        checked={v.ack}
        onChange={(ack) => setV({ ...v, ack })}
      />
      <CheckField
        name="publish"
        label={editing ? 'Publish as a new version now' : 'Publish now'}
        description="Unpublished policies are drafts and are not visible to employees."
        checked={v.publish}
        onChange={(publish) => setV({ ...v, publish })}
      />
    </FormModal>
  );
}

function PolicyDrawer({ id, onClose }: { id: string | null; onClose: () => void }) {
  const q = usePolicy(id);
  const [tab, setTab] = useState('versions');
  const acks = useAcknowledgements(id, tab === 'acks');
  const [editing, setEditing] = useState(false);
  return (
    <Drawer open={id !== null} onClose={onClose} title={q.data?.title ?? 'Policy'}>
      <div data-testid="policy-drawer" className="space-y-4">
        <QueryBoundary query={q} rows={3}>
          {(p) => (
            <>
              <div className="flex flex-wrap items-center gap-3">
                <StatusChip thing="policy" status={p.status} map={policyStatusMap} />
                <span className="text-sm font-bold">{versionLabel(p.version)}</span>
                {p.owner ? <span className="text-sm text-muted">Owner: {p.owner}</span> : null}
                <Can permission="content:manage">
                  <Button
                    size="sm"
                    variant="outline"
                    className="ml-auto"
                    data-testid="btn-edit"
                    onClick={() => setEditing(true)}
                  >
                    Edit
                  </Button>
                </Can>
              </div>
              {p.file_name ? <p className="text-sm text-muted">Attachment: {p.file_name}</p> : null}
              <TabBar
                idPrefix="policy"
                label="Policy details"
                active={tab}
                onChange={setTab}
                tabs={[
                  { key: 'versions', label: 'Versions' },
                  { key: 'acks', label: 'Acknowledgements' },
                ]}
              />
              <TabPanel idPrefix="policy" name="versions" active={tab}>
                {p.versions && p.versions.length > 0 ? (
                  <ol className="space-y-3" aria-label="Version history">
                    {p.versions.map((v, i) => (
                      <li key={i} className="rounded-xl border border-line p-3 text-sm">
                        <p className="font-extrabold">{versionLabel(v.version)}</p>
                        <p className="text-xs text-muted">
                          {formatDate(v.published_at ?? v.created_at)}
                          {v.author ? ` · ${v.author}` : ''}
                        </p>
                        {v.change_note ? <p className="mt-1">{v.change_note}</p> : null}
                      </li>
                    ))}
                  </ol>
                ) : (
                  <p className="text-sm text-muted">No earlier versions.</p>
                )}
              </TabPanel>
              <TabPanel idPrefix="policy" name="acks" active={tab}>
                <QueryBoundary
                  query={acks}
                  rows={4}
                  isEmpty={(d) => d.length === 0}
                  empty={{
                    title:
                      p.requires_acknowledgement === false
                        ? 'Acknowledgement is not required'
                        : 'No one has been asked yet',
                    icon: 'check',
                  }}
                >
                  {(rows) => {
                    const done = rows.filter((r) => r.acknowledged_at).length;
                    return (
                      <div className="space-y-3" data-testid="ack-tracking">
                        <div className="flex items-center gap-3 text-sm font-bold">
                          <Progress label="Acknowledged" value={done} max={rows.length} />
                          {done} of {rows.length}
                        </div>
                        <ul className="divide-y divide-line text-sm">
                          {rows.map((r, i) => (
                            <li
                              key={r.id ?? i}
                              data-testid="row-acks"
                              className="flex items-center justify-between gap-3 py-2"
                            >
                              <span>
                                <span className="font-bold">{r.employee_name ?? r.name}</span>
                                {r.department ? (
                                  <span className="ml-2 text-xs text-muted">{r.department}</span>
                                ) : null}
                              </span>
                              <span className={r.acknowledged_at ? 'text-good' : 'text-warn'}>
                                {r.acknowledged_at
                                  ? `Acknowledged ${formatDateTime(r.acknowledged_at)}`
                                  : 'Pending'}
                              </span>
                            </li>
                          ))}
                        </ul>
                      </div>
                    );
                  }}
                </QueryBoundary>
              </TabPanel>
              {editing ? <PolicyDialog open policy={p} onClose={() => setEditing(false)} /> : null}
            </>
          )}
        </QueryBoundary>
      </div>
    </Drawer>
  );
}

export function PoliciesView() {
  const [q, setQ] = useState('');
  const [status, setStatus] = useState('');
  const dq = useDebounced(q, 300);
  const res = usePolicies({ q: dq, status });
  const [creating, setCreating] = useState(false);
  const [open, setOpen] = useState<string | null>(null);
  const columns: GridColumn<Policy>[] = [
    { key: 'title', header: 'Document', cell: (p) => <span className="font-bold">{p.title}</span> },
    { key: 'owner', header: 'Owner', cell: (p) => p.owner ?? '-' },
    { key: 'version', header: 'Version', cell: (p) => versionLabel(p.version) },
    {
      key: 'status',
      header: 'Status',
      cell: (p) => <StatusChip thing="policy" status={p.status} map={policyStatusMap} />,
    },
    {
      key: 'ack',
      header: 'Acknowledged',
      cell: (p) =>
        p.acknowledged_pct != null ? (
          `${Math.round(p.acknowledged_pct)}%`
        ) : (
          <span className="text-muted">-</span>
        ),
    },
    { key: 'updated', header: 'Updated', cell: (p) => formatDate(p.updated_at) },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (p) => (
        <Button
          size="sm"
          variant="ghost"
          data-testid="btn-open"
          aria-label={`Open ${p.title}`}
          onClick={() => setOpen(p.id)}
        >
          Open
        </Button>
      ),
    },
  ];
  return (
    <div data-testid="page-admin-policies" className="space-y-6">
      <PageHeader
        title="Policies"
        description="Publish, version and track acknowledgement."
        actions={
          <Can permission="content:manage">
            <Button icon="plus" data-testid="btn-new-policy" onClick={() => setCreating(true)}>
              New policy
            </Button>
          </Can>
        }
      />
      <Card>
        <FilterBar className="mb-4">
          <SearchBox name="admin-policies" value={q} onChange={setQ} placeholder="Search policies" />
          <Select
            data-testid="filter-status"
            aria-label="Filter by status"
            className="w-44"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
          >
            <option value="">Any status</option>
            <option value="draft">Draft</option>
            <option value="in_review">In review</option>
            <option value="published">Published</option>
            <option value="archived">Archived</option>
          </Select>
        </FilterBar>
        <QueryBoundary
          query={res}
          isEmpty={(d) => d.length === 0}
          empty={{
            title: 'No policies found',
            description: 'Create a policy or change the filters.',
            icon: 'doc',
          }}
        >
          {(rows) => (
            <DataGrid
              name="admin-policies"
              caption="Policy library"
              columns={columns}
              rows={rows}
              rowKey={(r) => r.id}
              minWidth={760}
              onRowClick={(r) => setOpen(r.id)}
              rowLabel={(r) => `Open ${r.title}`}
            />
          )}
        </QueryBoundary>
      </Card>
      <PolicyDialog open={creating} onClose={() => setCreating(false)} />
      <PolicyDrawer id={open} onClose={() => setOpen(null)} />
    </div>
  );
}
