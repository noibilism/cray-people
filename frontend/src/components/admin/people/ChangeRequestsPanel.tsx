'use client';

import { useState } from 'react';
import { Button, EmptyState, Panel, Textarea, useToast } from '@/components/ui';
import { FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { useChangeRequests, useDecideChangeRequest } from '@/features/people/hooks';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';

type Pending = { id: string; label: string } | null;

/** Pending profile change requests across the company. Approve applies the change; reject needs a reason. */
export function ChangeRequestsPanel() {
  const q = useChangeRequests();
  const decide = useDecideChangeRequest();
  const toast = useToast();
  const [rejecting, setRejecting] = useState<Pending>(null);
  const [reason, setReason] = useState('');
  const [reasonError, setReasonError] = useState<string | undefined>();
  const rows = q.data ?? [];

  function approve(id: string) {
    decide.mutate(
      { id, decision: 'approve' },
      {
        onSuccess: () => toast.success('Change approved'),
        onError: (e) => toast.error('Could not update the request', errorMessage(e)),
      },
    );
  }
  function reject() {
    if (!rejecting) return;
    if (!reason.trim()) return setReasonError('Give a reason so the employee knows why');
    setReasonError(undefined);
    decide.mutate(
      { id: rejecting.id, decision: 'reject', reason: reason.trim() },
      {
        onSuccess: () => {
          toast.success('Change rejected');
          setRejecting(null);
          setReason('');
        },
        onError: (e) => toast.error('Could not update the request', errorMessage(e)),
      },
    );
  }

  return (
    <Panel
      title="Pending change requests"
      description="Requested by employees. Sensitive changes need approval."
      headingLevel={2}
    >
      {rows.length === 0 ? (
        <EmptyState
          title={q.isLoading ? 'Loading' : 'No pending requests'}
          description="Nothing is waiting for review."
          icon="doc"
        />
      ) : (
        <ul data-testid="list-change-requests" className="divide-y divide-soft">
          {rows.map((r) => (
            <li
              key={r.id}
              data-testid="row-change-requests"
              className="flex flex-wrap items-center gap-3 py-3 text-sm"
            >
              <div className="min-w-0 flex-1">
                <p className="font-bold">
                  {r.employee_name ? `${r.employee_name}: ` : ''}
                  {r.label ?? r.field}
                </p>
                <p className="text-xs text-muted">
                  {r.current ? `${r.current} to ` : ''}
                  {r.requested ?? '-'}
                </p>
              </div>
              <Can permission="people:write">
                <Button
                  size="sm"
                  variant="outline"
                  data-testid="btn-reject"
                  onClick={() => setRejecting({ id: r.id, label: r.label ?? r.field })}
                >
                  Reject
                </Button>
                <Button
                  size="sm"
                  data-testid="btn-approve"
                  loading={decide.isPending && decide.variables?.id === r.id}
                  onClick={() => approve(r.id)}
                >
                  Approve
                </Button>
              </Can>
            </li>
          ))}
        </ul>
      )}
      <FormDialog
        open={rejecting !== null}
        onClose={() => setRejecting(null)}
        testid="reject"
        title="Reject change"
        description={rejecting ? `Decline the requested change to ${rejecting.label}.` : undefined}
        submitLabel="Reject"
        danger
        loading={decide.isPending}
        onSubmit={reject}
      >
        <FormField name="reason" label="Reason" required error={reasonError}>
          <Textarea
            data-testid="field-reason"
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </FormField>
      </FormDialog>
    </Panel>
  );
}
