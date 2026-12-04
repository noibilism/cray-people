'use client';

import { DepartmentSelect, EntitySelect } from '@/components/selects';
import { useEffect, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Panel } from '@/components/ui/Card';
import { Input, Select, Textarea } from '@/components/ui/Form';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useToast } from '@/components/ui/Toast';
import { formatDate } from '@/lib/format';
import { useSaveVacancy, useVacancies, useVacancyAction } from '@/features/admin-recruitment/hooks';
import { isLive, vacancyStatus, type Vacancy } from '@/features/admin-recruitment/schemas';
import { splitApiError } from '@/features/workflow/util';
import { ConfirmDialog, FormDialog, FormField } from '@/components/admin/workflow/dialogs';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { StatusChip } from '@/components/admin/workflow/StatusChip';

const blank = {
  title: '',
  department_id: '',
  location: '',
  entity_id: '',
  employment_type: 'full_time',
  work_mode: 'hybrid',
  description: '',
  requirements: '',
  closes_at: '',
};

function VacancyDialog({
  vacancy,
  open,
  onClose,
}: {
  vacancy: Vacancy | null;
  open: boolean;
  onClose: () => void;
}) {
  const save = useSaveVacancy(vacancy?.id);
  const [f, setF] = useState(blank);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (!open) return;
    setErrors({});
    setFormError(null);
    setF(
      vacancy
        ? {
            title: vacancy.title,
            department_id: vacancy.department_id ?? '',
            location: vacancy.location ?? '',
            entity_id: vacancy.entity_id ?? '',
            employment_type: vacancy.employment_type ?? 'full_time',
            work_mode: vacancy.work_mode ?? 'hybrid',
            description: vacancy.description ?? '',
            requirements: vacancy.requirements ?? '',
            closes_at: vacancy.closes_at?.slice(0, 10) ?? '',
          }
        : blank,
    );
  }, [open, vacancy]);

  const submit = async () => {
    const errs: Record<string, string> = {};
    if (!f.title.trim()) errs.title = 'Give the role a title';
    if (!f.department_id) errs.department = 'Which department is hiring?';
    if (!f.location.trim()) errs.location = 'Where is the role based?';
    if (!f.description.trim()) errs.description = 'Describe the role';
    setErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length) return;
    try {
      await save.mutateAsync({
        ...f,
        title: f.title.trim(),
        entity_id: f.entity_id || undefined,
        closes_at: f.closes_at || undefined,
        requirements: f.requirements.trim() || undefined,
      });
      onClose();
    } catch (e) {
      const s = splitApiError(e);
      setErrors(s.fields);
      setFormError(s.form);
    }
  };
  const set = (k: keyof typeof blank, v: string) => setF((p) => ({ ...p, [k]: v }));
  return (
    <FormDialog
      open={open}
      onClose={onClose}
      testid="vacancy"
      title={vacancy ? 'Edit vacancy' : 'New vacancy'}
      description="Saved as a draft. Publish it when you are ready for applications."
      submitLabel={vacancy ? 'Save changes' : 'Save draft'}
      loading={save.isPending}
      error={formError}
      onSubmit={submit}
    >
      <FormField name="title" label="Job title" required error={errors.title}>
        <Input data-testid="field-title" value={f.title} onChange={(e) => set('title', e.target.value)} />
      </FormField>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField
          name="department"
          label="Department"
          required
          error={errors.department ?? errors.department_id}
          {...(vacancy && !vacancy.department_id && vacancy.department
            ? { hint: `Currently the free text "${vacancy.department}". Choose the department it belongs to.` }
            : {})}
        >
          <DepartmentSelect
            name="department"
            data-testid="field-department"
            required
            value={f.department_id}
            onChange={(v) => set('department_id', v)}
          />
        </FormField>
        <FormField name="location" label="Location" required error={errors.location}>
          <Input
            data-testid="field-location"
            value={f.location}
            onChange={(e) => set('location', e.target.value)}
          />
        </FormField>
        <FormField name="entity_id" label="Hiring entity" error={errors.entity_id}>
          <EntitySelect
            name="entity_id"
            data-testid="field-entity_id"
            emptyLabel="Not set"
            value={f.entity_id}
            onChange={(v) => set('entity_id', v)}
          />
        </FormField>
        <FormField name="closes_at" label="Closing date" error={errors.closes_at}>
          <Input
            data-testid="field-closes_at"
            type="date"
            value={f.closes_at}
            onChange={(e) => set('closes_at', e.target.value)}
          />
        </FormField>
        <FormField name="employment_type" label="Employment type">
          <Select
            data-testid="field-employment_type"
            value={f.employment_type}
            onChange={(e) => set('employment_type', e.target.value)}
          >
            <option value="full_time">Full time</option>
            <option value="part_time">Part time</option>
            <option value="contract">Contract</option>
            <option value="internship">Internship</option>
          </Select>
        </FormField>
        <FormField name="work_mode" label="Work mode">
          <Select
            data-testid="field-work_mode"
            value={f.work_mode}
            onChange={(e) => set('work_mode', e.target.value)}
          >
            <option value="on_site">On site</option>
            <option value="hybrid">Hybrid</option>
            <option value="remote">Remote</option>
          </Select>
        </FormField>
      </div>
      <FormField name="description" label="Description" required error={errors.description}>
        <Textarea
          data-testid="field-description"
          rows={4}
          value={f.description}
          onChange={(e) => set('description', e.target.value)}
        />
      </FormField>
      <FormField name="requirements" label="Requirements" error={errors.requirements}>
        <Textarea
          data-testid="field-requirements"
          rows={3}
          value={f.requirements}
          onChange={(e) => set('requirements', e.target.value)}
        />
      </FormField>
    </FormDialog>
  );
}

export function VacanciesPanel() {
  const q = useVacancies();
  const publish = useVacancyAction('publish');
  const close = useVacancyAction('close');
  const toast = useToast();
  const rows = q.data?.data ?? [];
  const [editing, setEditing] = useState<Vacancy | null>(null);
  const [dlg, setDlg] = useState(false);
  const [closing, setClosing] = useState<Vacancy | null>(null);

  const copy = async (v: Vacancy) => {
    const url = `${window.location.origin}/careers/${v.id}`;
    try {
      await navigator.clipboard.writeText(url);
      toast.success('Careers link copied', url);
    } catch {
      toast.info('Careers link', url);
    }
  };

  return (
    <Panel
      title="Vacancies"
      actions={
        <Button
          size="sm"
          icon="plus"
          data-testid="btn-new-vacancy"
          onClick={() => {
            setEditing(null);
            setDlg(true);
          }}
        >
          New vacancy
        </Button>
      }
    >
      <QueryState
        query={q}
        isEmpty={rows.length === 0}
        empty={{ title: 'No vacancies yet', description: 'Create one, then publish it to the careers page.' }}
      >
        <div data-testid="list-vacancies">
          <Table caption="Vacancies" minWidth={820}>
            <THead>
              <tr>
                <Th>Role</Th>
                <Th>Entity</Th>
                <Th align="right">Applicants</Th>
                <Th>Status</Th>
                <Th>Posted</Th>
                <Th>Actions</Th>
              </tr>
            </THead>
            <TBody>
              {rows.map((v) => {
                const st = vacancyStatus(v.status);
                const live = isLive(v.status);
                return (
                  <Tr key={v.id} data-testid="row-vacancies">
                    <Td>
                      <p className="font-bold">{v.title}</p>
                      <p className="text-xs text-muted">
                        {[v.department_path ?? v.department, v.location].filter(Boolean).join(' · ')}
                      </p>
                    </Td>
                    <Td>{v.entity_name ?? '-'}</Td>
                    <Td align="right">{v.applicants_count ?? 0}</Td>
                    <Td>
                      <StatusChip thing="vacancy" kind={st.kind} label={st.label} />
                    </Td>
                    <Td>{formatDate(v.posted_at)}</Td>
                    <Td>
                      <span className="flex flex-wrap gap-1.5">
                        {!live && st.key !== 'closed' ? (
                          <Button
                            size="sm"
                            data-testid="btn-publish"
                            aria-label={`Publish ${v.title}`}
                            loading={publish.isPending && publish.variables === v.id}
                            onClick={() => publish.mutate(v.id)}
                          >
                            Publish
                          </Button>
                        ) : null}
                        {live ? (
                          <>
                            <Button
                              size="sm"
                              variant="outline"
                              data-testid="btn-copy-link"
                              aria-label={`Copy careers link for ${v.title}`}
                              onClick={() => copy(v)}
                            >
                              Copy link
                            </Button>
                            <Button
                              size="sm"
                              variant="danger"
                              data-testid="btn-close"
                              aria-label={`Close ${v.title}`}
                              onClick={() => setClosing(v)}
                            >
                              Close
                            </Button>
                          </>
                        ) : null}
                        <Button
                          size="sm"
                          variant="ghost"
                          data-testid="btn-edit"
                          aria-label={`Edit ${v.title}`}
                          onClick={() => {
                            setEditing(v);
                            setDlg(true);
                          }}
                        >
                          Edit
                        </Button>
                      </span>
                    </Td>
                  </Tr>
                );
              })}
            </TBody>
          </Table>
        </div>
      </QueryState>
      <VacancyDialog vacancy={editing} open={dlg} onClose={() => setDlg(false)} />
      <ConfirmDialog
        open={closing !== null}
        onClose={() => setClosing(null)}
        title="Close this vacancy?"
        message={
          closing
            ? `${closing.title} leaves the public careers page straight away. Candidates already in the pipeline stay.`
            : ''
        }
        confirmLabel="Close vacancy"
        danger
        loading={close.isPending}
        onConfirm={() => closing && close.mutate(closing.id, { onSettled: () => setClosing(null) })}
      />
    </Panel>
  );
}
