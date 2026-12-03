'use client';

import { useEffect, useState } from 'react';
import { Input, Select } from '@/components/ui/Form';
import { Modal } from '@/components/ui/Modal';
import { ErrorState } from '@/components/ui/EmptyState';
import { SkeletonRows } from '@/components/ui/Skeleton';
import { Button } from '@/components/ui/Button';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { errorMessage } from '@/lib/errors';
import { useEntities } from '@/features/admin-payroll/hooks';
import { useCompare, useHire } from '@/features/admin-recruitment/hooks';
import { CRITERIA, stageLabel } from '@/features/admin-recruitment/schemas';
import { splitApiError, titleCase } from '@/features/workflow/util';
import { FormDialog, FormField } from '@/components/admin/workflow/dialogs';

export function HireDialog({
  target,
  onClose,
  onHired,
}: {
  target: { id: string; name: string } | null;
  onClose: () => void;
  onHired?: () => void;
}) {
  const hire = useHire();
  const entities = useEntities();
  const [f, setF] = useState({ start_date: '', entity: '' });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (target) {
      setF({ start_date: '', entity: '' });
      setErrors({});
      setFormError(null);
    }
  }, [target]);
  const submit = async () => {
    const errs: Record<string, string> = {};
    if (!f.start_date) errs.start_date = 'Choose a start date';
    if (!f.entity) errs.entity = 'Choose the hiring entity';
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length || !target) return;
    try {
      await hire.mutateAsync({ id: target.id, ...f });
      onHired?.();
      onClose();
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };
  return (
    <FormDialog
      open={target !== null}
      onClose={onClose}
      testid="hire"
      title={target ? `Hire ${target.name}` : 'Hire'}
      description="This creates the employee record and starts their onboarding checklist."
      submitLabel="Confirm hire"
      loading={hire.isPending}
      error={formError}
      onSubmit={submit}
    >
      <FormField name="start_date" label="Start date" required error={errors.start_date}>
        <Input
          data-testid="field-start_date"
          type="date"
          value={f.start_date}
          onChange={(e) => setF({ ...f, start_date: e.target.value })}
        />
      </FormField>
      <FormField name="entity" label="Hiring entity" required error={errors.entity}>
        <Select
          data-testid="field-entity"
          value={f.entity}
          onChange={(e) => setF({ ...f, entity: e.target.value })}
        >
          <option value="">Select an entity</option>
          {(entities.data?.data ?? []).map((en) => (
            <option key={en.id} value={en.id}>
              {en.name}
            </option>
          ))}
        </Select>
      </FormField>
    </FormDialog>
  );
}

export function CompareDialog({ ids, open, onClose }: { ids: string[]; open: boolean; onClose: () => void }) {
  const q = useCompare(ids, open);
  const rows = q.data?.data ?? [];
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Compare candidates"
      description="Average scorecard ratings side by side."
    >
      <div data-testid="dialog-compare">
        {q.isLoading ? (
          <SkeletonRows rows={4} />
        ) : q.isError ? (
          <ErrorState message={errorMessage(q.error)} onRetry={() => q.refetch()} />
        ) : (
          <Table caption="Candidate comparison" minWidth={420}>
            <THead>
              <tr>
                <Th>Criterion</Th>
                {rows.map((r) => (
                  <Th key={r.id} align="right">
                    {r.name}
                  </Th>
                ))}
              </tr>
            </THead>
            <TBody>
              <Tr>
                <Td className="font-bold">Stage</Td>
                {rows.map((r) => (
                  <Td key={r.id} align="right">
                    {r.stage ? stageLabel(r.stage) : '-'}
                  </Td>
                ))}
              </Tr>
              {CRITERIA.map((c) => (
                <Tr key={c}>
                  <Td className="font-bold">{c}</Td>
                  {rows.map((r) => (
                    <Td key={r.id} align="right">
                      {r.ratings?.find((x) => x.criterion === c)?.score ?? '-'}
                    </Td>
                  ))}
                </Tr>
              ))}
              <Tr>
                <Td className="font-bold">Overall</Td>
                {rows.map((r) => (
                  <Td key={r.id} align="right" className="font-extrabold">
                    {r.score ?? '-'}
                  </Td>
                ))}
              </Tr>
              <Tr>
                <Td className="font-bold">Recommendation</Td>
                {rows.map((r) => (
                  <Td key={r.id} align="right">
                    {r.recommendation ? titleCase(r.recommendation) : '-'}
                  </Td>
                ))}
              </Tr>
            </TBody>
          </Table>
        )}
        <div className="mt-5 flex justify-end">
          <Button variant="outline" data-testid="btn-cancel" onClick={onClose}>
            Close
          </Button>
        </div>
      </div>
    </Modal>
  );
}
