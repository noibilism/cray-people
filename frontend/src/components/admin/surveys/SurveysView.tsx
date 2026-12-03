'use client';

import { useState } from 'react';
import { Button, Card, Chip, Kpi, KpiGrid, PageHeader, Panel, useToast } from '@/components/ui';
import { HBars } from '@/components/charts';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import { TabBar, TabPanel } from '@/components/admin/ops/TabBar';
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
import {
  MIN_COHORT,
  isSuppressed,
  surveyStatusMap,
  useCreateSurvey,
  useEnps,
  useSurveyResults,
  useSurveyTransition,
  useSurveys,
  type Survey,
} from '@/features/surveys';

interface QDraft {
  text: string;
  type: 'scale' | 'text' | 'enps';
}

function SurveyDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const create = useCreateSurvey();
  const toast = useToast();
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [anonymous, setAnonymous] = useState(true);
  const [qs, setQs] = useState<QDraft[]>([]);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');

  function close() {
    setTitle('');
    setDescription('');
    setAnonymous(true);
    setQs([]);
    setErrors({});
    setFormError('');
    onClose();
  }
  function submit() {
    const errs: Errors = {};
    if (!title.trim()) errs.title = 'Enter a survey title';
    if (qs.length === 0) errs.questions = 'Add at least one question';
    qs.forEach((q, i) => {
      if (!q.text.trim()) errs[`question_${i + 1}`] = 'Enter the question';
    });
    setErrors(errs);
    if (Object.keys(errs).length) return;
    create.mutate(
      {
        title: title.trim(),
        description: description.trim(),
        anonymous,
        questions: qs.map((q) => ({ text: q.text.trim(), type: q.type, required: true })),
      },
      {
        onSuccess: () => {
          toast.success('Survey saved as draft', title.trim());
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
      name="survey"
      title="New survey"
      description="Save as a draft, then launch when you are ready."
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel="Save draft"
      loading={create.isPending}
      formError={formError}
    >
      <TextField
        name="title"
        label="Survey title"
        required
        value={title}
        onChange={setTitle}
        error={errors.title}
      />
      <TextareaField
        name="description"
        label="Description"
        rows={2}
        value={description}
        onChange={setDescription}
      />
      <CheckField
        name="anonymous"
        label="Anonymous responses"
        description="Answers are never stored with the person who gave them. Results show only for groups of 5 or more."
        checked={anonymous}
        onChange={setAnonymous}
      />
      <fieldset className="space-y-3 rounded-xl border border-line p-4">
        <legend className="px-1 text-[13px] font-bold">Questions</legend>
        {qs.map((q, i) => (
          <div
            key={i}
            className="grid gap-3 rounded-lg bg-page p-3 sm:grid-cols-[1fr_160px_auto] sm:items-end"
          >
            <TextField
              name={`question_${i + 1}`}
              label={`Question ${i + 1}`}
              value={q.text}
              onChange={(text) => setQs((l) => l.map((x, j) => (j === i ? { ...x, text } : x)))}
              error={errors[`question_${i + 1}`]}
            />
            <SelectField
              name={`type_${i + 1}`}
              label="Answer type"
              value={q.type}
              onChange={(type) =>
                setQs((l) => l.map((x, j) => (j === i ? { ...x, type: type as QDraft['type'] } : x)))
              }
              options={[
                { value: 'scale', label: 'Scale 1 to 5' },
                { value: 'enps', label: 'eNPS 0 to 10' },
                { value: 'text', label: 'Free text' },
              ]}
            />
            <Button
              variant="ghost"
              size="sm"
              aria-label={`Remove question ${i + 1}`}
              onClick={() => setQs((l) => l.filter((_, j) => j !== i))}
            >
              Remove
            </Button>
          </div>
        ))}
        {errors.questions ? (
          <p role="alert" data-testid="error-questions" className="text-xs font-semibold text-bad">
            {errors.questions}
          </p>
        ) : null}
        <Button
          size="sm"
          variant="outline"
          icon="plus"
          data-testid="btn-add-question"
          onClick={() => setQs((l) => [...l, { text: '', type: 'scale' }])}
        >
          Add question
        </Button>
      </fieldset>
    </FormModal>
  );
}

function Results({ survey }: { survey: Survey }) {
  const q = useSurveyResults(survey.id);
  return (
    <Panel title={`Results: ${survey.title}`} description={survey.anonymous ? 'Anonymous survey' : undefined}>
      <div data-testid="survey-results">
        <QueryBoundary query={q} rows={3}>
          {(r) => {
            const min = r.min_cohort ?? MIN_COHORT;
            if (isSuppressed(r))
              return (
                <p
                  data-testid="min-cohort-notice"
                  role="status"
                  className="rounded-xl bg-cream px-4 py-3 text-sm font-semibold text-navy"
                >
                  Results show only for groups of {min} or more, to protect anonymity. This survey has{' '}
                  {r.responses} {r.responses === 1 ? 'response' : 'responses'} so far.
                </p>
              );
            return (
              <div className="space-y-5">
                <KpiGrid min={160}>
                  <Kpi
                    label="Responses"
                    value={r.responses}
                    sub={r.invited ? `of ${r.invited}` : undefined}
                  />
                  <Kpi
                    label="Response rate"
                    value={r.response_rate != null ? `${Math.round(r.response_rate)}%` : '-'}
                  />
                  {r.enps != null ? <Kpi label="eNPS" value={r.enps > 0 ? `+${r.enps}` : r.enps} /> : null}
                </KpiGrid>
                {r.categories.length > 0 ? (
                  <HBars
                    label="Score by category"
                    max={100}
                    rows={r.categories.map((c) => ({ name: c.name, value: Math.round(c.score) }))}
                  />
                ) : null}
                {r.questions.length > 0 ? (
                  <ul className="divide-y divide-line">
                    {r.questions.map((qq, i) => (
                      <li
                        key={String(qq.id ?? i)}
                        className="flex items-center justify-between gap-4 py-2.5 text-sm"
                      >
                        <span>{qq.text}</span>
                        <span data-testid="survey-result-value" className="font-extrabold">
                          {qq.average != null ? qq.average.toFixed(1) : `${qq.responses ?? 0} answers`}
                        </span>
                      </li>
                    ))}
                  </ul>
                ) : null}
              </div>
            );
          }}
        </QueryBoundary>
      </div>
    </Panel>
  );
}

function SurveysTab() {
  const q = useSurveys();
  const trans = useSurveyTransition();
  const toast = useToast();
  const [selected, setSelected] = useState<Survey | null>(null);
  const [closing, setClosing] = useState<Survey | null>(null);
  const [err, setErr] = useState('');

  const columns: GridColumn<Survey>[] = [
    {
      key: 'title',
      header: 'Survey',
      cell: (s) => (
        <span className="font-bold">
          {s.title}
          {s.anonymous ? (
            <span className="ml-2 align-middle">
              <Chip kind="info">Anonymous</Chip>
            </span>
          ) : null}
        </span>
      ),
    },
    {
      key: 'status',
      header: 'Status',
      cell: (s) => <StatusChip thing="survey" status={s.status} map={surveyStatusMap} />,
    },
    {
      key: 'responses',
      header: 'Responses',
      align: 'right',
      cell: (s) => (s.response_rate != null ? `${Math.round(s.response_rate)}%` : (s.responses ?? 0)),
    },
    {
      key: 'actions',
      header: <span className="sr-only">Actions</span>,
      align: 'right',
      cell: (s) => (
        <Can permission="surveys:manage">
          {s.status === 'draft' ? (
            <Button
              size="sm"
              variant="outline"
              data-testid="btn-launch"
              loading={trans.isPending && trans.variables?.id === s.id}
              onClick={() =>
                trans.mutate(
                  { id: s.id, action: 'launch' },
                  {
                    onSuccess: () => toast.success('Survey launched', s.title),
                    onError: (e) => toast.error('Could not launch', errorMessage(e)),
                  },
                )
              }
            >
              Launch
            </Button>
          ) : s.status === 'live' || s.status === 'open' || s.status === 'launched' ? (
            <Button size="sm" variant="outline" data-testid="btn-close" onClick={() => setClosing(s)}>
              Close
            </Button>
          ) : null}
        </Can>
      ),
    },
  ];

  return (
    <div className="space-y-6">
      <QueryBoundary
        query={q}
        isEmpty={(d) => d.length === 0}
        empty={{
          title: 'No surveys yet',
          description: 'Create a pulse or engagement survey.',
          icon: 'pulse',
        }}
      >
        {(rows) => (
          <>
            <DataGrid
              name="surveys"
              caption="Surveys. Select a row to see its results."
              columns={columns}
              rows={rows}
              rowKey={(r) => r.id}
              minWidth={560}
              onRowClick={setSelected}
              rowLabel={(r) => `Show results for ${r.title}`}
              selectedKey={selected?.id ?? null}
            />
            {selected ? (
              <Results survey={selected} />
            ) : (
              <p className="text-sm text-muted">Select a survey to see its results.</p>
            )}
          </>
        )}
      </QueryBoundary>
      <ConfirmDialog
        open={closing !== null}
        title="Close this survey?"
        body={<>People will no longer be able to respond to {closing?.title}.</>}
        confirmLabel="Close survey"
        loading={trans.isPending}
        error={err}
        onClose={() => {
          setClosing(null);
          setErr('');
        }}
        onConfirm={() =>
          closing &&
          trans.mutate(
            { id: closing.id, action: 'close' },
            {
              onSuccess: () => {
                toast.success('Survey closed', closing.title);
                setClosing(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          )
        }
      />
    </div>
  );
}

function EnpsTab() {
  const q = useEnps(true);
  return (
    <QueryBoundary query={q} rows={2}>
      {(e) => {
        const min = e.min_cohort ?? MIN_COHORT;
        const hidden = e.score == null || (e.responses != null && e.responses < min);
        return (
          <div className="space-y-4">
            <KpiGrid min={180}>
              <Kpi
                label="eNPS"
                value={
                  <span data-testid="enps-score">
                    {hidden ? 'n/a' : e.score! > 0 ? `+${e.score}` : e.score}
                  </span>
                }
                sub={
                  e.previous_score != null && e.score != null
                    ? `${e.score - e.previous_score >= 0 ? '+' : ''}${e.score - e.previous_score} vs previous`
                    : undefined
                }
              />
              <Kpi label="Promoters" value={hidden ? '-' : (e.promoters ?? 0)} />
              <Kpi label="Passives" value={hidden ? '-' : (e.passives ?? 0)} />
              <Kpi label="Detractors" value={hidden ? '-' : (e.detractors ?? 0)} />
            </KpiGrid>
            {hidden ? (
              <p data-testid="min-cohort-notice-enps" className="text-sm text-muted">
                eNPS shows once at least {min} people have answered.
              </p>
            ) : null}
          </div>
        );
      }}
    </QueryBoundary>
  );
}

export function SurveysView() {
  const [tab, setTab] = useState('surveys');
  const [creating, setCreating] = useState(false);
  return (
    <div data-testid="page-admin-surveys" className="space-y-6">
      <PageHeader
        title="Surveys"
        description="Design, send and analyse."
        actions={
          <Can permission="surveys:manage">
            <Button icon="plus" data-testid="btn-new-survey" onClick={() => setCreating(true)}>
              New survey
            </Button>
          </Can>
        }
      />
      <Card padded={false}>
        <div className="px-4 pt-2">
          <TabBar
            idPrefix="surveys"
            label="Survey sections"
            active={tab}
            onChange={setTab}
            tabs={[
              { key: 'surveys', label: 'All surveys' },
              { key: 'enps', label: 'eNPS' },
            ]}
          />
        </div>
        <div className="p-6">
          <TabPanel idPrefix="surveys" name="surveys" active={tab}>
            <SurveysTab />
          </TabPanel>
          <TabPanel idPrefix="surveys" name="enps" active={tab}>
            <EnpsTab />
          </TabPanel>
        </div>
      </Card>
      <SurveyDialog open={creating} onClose={() => setCreating(false)} />
    </div>
  );
}
