'use client';

import { useState } from 'react';
import { Button, Card, Chip, FilterBar, LoadMore, PageHeader, Select, useToast } from '@/components/ui';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { StatusChip } from '@/components/admin/ops/StatusChip';
import { DataGrid, type GridColumn } from '@/components/admin/ops/DataGrid';
import {
  CheckField,
  ConfirmDialog,
  FormModal,
  SelectField,
  TextField,
  TextareaField,
  apiErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import { newsStatusMap, useNewsList, useNewsMutations, type NewsPost } from '@/features/news';

function NewsDialog({
  open,
  post,
  onClose,
}: {
  open: boolean;
  post?: NewsPost | null | undefined;
  onClose: () => void;
}) {
  const { create, update } = useNewsMutations();
  const toast = useToast();
  const init = () => ({
    title: post?.title ?? '',
    summary: post?.summary ?? '',
    body: post?.body ?? '',
    status: post?.status ?? 'draft',
    pinned: post?.pinned ?? false,
  });
  const [v, setV] = useState(init);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  function close() {
    setV(init());
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    const errs: Errors = {};
    if (!v.title.trim()) errs.title = 'Enter a headline';
    else if (v.title.length > 200) errs.title = 'Keep the headline under 200 characters';
    if (v.summary.length > 500) errs.summary = 'Keep the summary under 500 characters';
    setErrors(errs);
    if (Object.keys(errs).length) return;
    const body = { ...v, title: v.title.trim() };
    const opts = {
      onSuccess: () => {
        toast.success(post ? 'Story updated' : 'Story saved', body.title);
        close();
      },
      onError: (e: unknown) => {
        const a = apiErrors(e);
        setErrors(a.fields);
        setFormError(a.form);
      },
    };
    if (post) update.mutate({ id: post.id, patch: body }, opts);
    else create.mutate(body, opts);
  }
  return (
    <FormModal
      name="news"
      title={post ? 'Edit story' : 'New story'}
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel={post ? 'Save changes' : 'Save story'}
      loading={create.isPending || update.isPending}
      formError={formError}
    >
      <TextField
        name="title"
        label="Headline"
        required
        value={v.title}
        onChange={(title) => setV({ ...v, title })}
        error={errors.title}
      />
      <TextareaField
        name="summary"
        label="Summary"
        rows={2}
        value={v.summary}
        onChange={(summary) => setV({ ...v, summary })}
        error={errors.summary}
        hint="Shown in the feed. Up to 500 characters."
      />
      <TextareaField
        name="body"
        label="Story"
        rows={8}
        value={v.body}
        onChange={(body) => setV({ ...v, body })}
        error={errors.body}
        hint="Plain text."
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          name="status"
          label="Status"
          value={v.status}
          onChange={(status) => setV({ ...v, status })}
          options={[
            { value: 'draft', label: 'Draft' },
            { value: 'published', label: 'Published' },
            { value: 'archived', label: 'Archived' },
          ]}
        />
        <div className="self-end pb-2">
          <CheckField
            name="pinned"
            label="Pin to the top of the feed"
            checked={v.pinned}
            onChange={(pinned) => setV({ ...v, pinned })}
          />
        </div>
      </div>
    </FormModal>
  );
}

export function NewsAdminView() {
  const [status, setStatus] = useState('');
  const q = useNewsList(status);
  const { update, remove } = useNewsMutations();
  const toast = useToast();
  const [editing, setEditing] = useState<NewsPost | null | 'new'>(null);
  const [deleting, setDeleting] = useState<NewsPost | null>(null);
  const [err, setErr] = useState('');

  const columns: GridColumn<NewsPost>[] = [
    {
      key: 'title',
      header: 'Story',
      cell: (n) => (
        <div>
          <p className="font-bold">
            {n.title}
            {n.pinned ? (
              <span className="ml-2 align-middle">
                <Chip kind="yellow">Pinned</Chip>
              </span>
            ) : null}
          </p>
          {n.summary ? <p className="line-clamp-1 text-xs text-muted">{n.summary}</p> : null}
        </div>
      ),
    },
    {
      key: 'status',
      header: 'Status',
      cell: (n) => <StatusChip thing="news" status={n.status} map={newsStatusMap} />,
    },
    { key: 'date', header: 'Published', cell: (n) => formatDate(n.published_at ?? n.created_at) },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (n) => (
        <Can permission="content:manage">
          <div className="flex justify-end gap-2">
            {n.status !== 'published' ? (
              <Button
                size="sm"
                variant="outline"
                data-testid="btn-publish"
                aria-label={`Publish ${n.title}`}
                onClick={() =>
                  update.mutate(
                    { id: n.id, patch: { status: 'published' } },
                    {
                      onSuccess: () => toast.success('Story published', n.title),
                      onError: (e) => toast.error('Could not publish', errorMessage(e)),
                    },
                  )
                }
              >
                Publish
              </Button>
            ) : null}
            <Button
              size="sm"
              variant="ghost"
              data-testid="btn-edit"
              aria-label={`Edit ${n.title}`}
              onClick={() => setEditing(n)}
            >
              Edit
            </Button>
            <Button
              size="sm"
              variant="ghost"
              data-testid="btn-delete"
              aria-label={`Delete ${n.title}`}
              onClick={() => setDeleting(n)}
            >
              Delete
            </Button>
          </div>
        </Can>
      ),
    },
  ];

  return (
    <div data-testid="page-admin-news" className="space-y-6">
      <PageHeader
        title="News"
        description="Write and publish stories for the company feed."
        actions={
          <Can permission="content:manage">
            <Button icon="plus" data-testid="btn-new-news" onClick={() => setEditing('new')}>
              New story
            </Button>
          </Can>
        }
      />
      <Card>
        <FilterBar className="mb-4">
          <Select
            data-testid="filter-status"
            aria-label="Filter by status"
            className="w-44"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
          >
            <option value="">Any status</option>
            <option value="draft">Draft</option>
            <option value="published">Published</option>
            <option value="archived">Archived</option>
          </Select>
        </FilterBar>
        <QueryBoundary
          query={q}
          isEmpty={(d) => d.pages.every((p) => p.data.length === 0)}
          empty={{
            title: 'No stories yet',
            description: 'Write the first story for the company feed.',
            icon: 'doc',
          }}
        >
          {(d) => (
            <>
              <DataGrid
                name="admin-news"
                caption="News stories"
                columns={columns}
                rows={d.pages.flatMap((p) => p.data)}
                rowKey={(r) => r.id}
                minWidth={640}
              />
              <LoadMore
                hasMore={Boolean(q.hasNextPage)}
                loading={q.isFetchingNextPage}
                onLoad={() => void q.fetchNextPage()}
              />
            </>
          )}
        </QueryBoundary>
      </Card>
      {editing !== null ? (
        <NewsDialog open post={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />
      ) : null}
      <ConfirmDialog
        open={deleting !== null}
        title="Delete this story?"
        body={<>{deleting?.title} is removed from the feed for everyone. This cannot be undone.</>}
        confirmLabel="Delete story"
        loading={remove.isPending}
        error={err}
        onClose={() => {
          setDeleting(null);
          setErr('');
        }}
        onConfirm={() =>
          deleting &&
          remove.mutate(deleting.id, {
            onSuccess: () => {
              toast.success('Story deleted', deleting.title);
              setDeleting(null);
            },
            onError: (e) => setErr(errorMessage(e)),
          })
        }
      />
    </div>
  );
}
