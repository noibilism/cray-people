'use client';

import { useEffect, useMemo, useState } from 'react';
import { Chip, Table, TBody, Td, Th, THead, Tr, useToast } from '@/components/ui';
import {
  FormModal,
  SelectField,
  TextField,
  TextareaField,
  apiErrors,
  zodErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import {
  useCompetencyMutations,
  useFamilies,
  useFamilyMutations,
  useGradeLevels,
  useLevelMutations,
  useMapToLadder,
  useSaveLevelNote,
} from '@/features/career/hooks';
import {
  MAP_RESULT,
  competencyForm,
  familyForm,
  levelForm,
  type CareerPerson,
  type Competency,
  type Family,
  type Level,
  type MapResult,
} from '@/features/career/schemas';

/** Shared form state: values, field errors, one form-level message. */
function useForm<T extends Record<string, string>>(open: boolean, initial: T) {
  const [v, setV] = useState<T>(initial);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  useEffect(() => {
    if (open) {
      setV(initial);
      setErrors({});
      setFormError('');
    }
    // `initial` is rebuilt on every render; reset only when the dialog opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const set = (k: keyof T) => (x: string) => setV((s) => ({ ...s, [k]: x }));
  return { v, set, errors, setErrors, formError, setFormError };
}

export function FamilyDialog({ open, onClose, family }: { open: boolean; onClose: () => void; family: Family | null }) {
  const { save } = useFamilyMutations();
  const toast = useToast();
  const f = useForm(open, { name: family?.name ?? '', code: family?.code ?? '', description: family?.description ?? '' });
  function submit() {
    const p = familyForm.safeParse(f.v);
    if (!p.success) return f.setErrors(zodErrors(p.error));
    f.setErrors({});
    save.mutate(
      { id: family?.id, body: p.data },
      {
        onSuccess: () => {
          toast.success(family ? 'Family saved' : 'Family added', p.data.name);
          onClose();
        },
        onError: (e) => {
          const a = apiErrors(e);
          f.setErrors(a.fields);
          f.setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="career-family"
      title={family ? 'Edit job family' : 'Add a job family'}
      description="A family is a line of work with its own levels, such as Engineering or Operations."
      open={open}
      onClose={onClose}
      onSubmit={submit}
      submitLabel={family ? 'Save family' : 'Add family'}
      loading={save.isPending}
      formError={f.formError}
    >
      <TextField name="name" label="Name" required value={f.v.name} onChange={f.set('name')} error={f.errors.name} placeholder="Engineering" />
      <TextField name="code" label="Short code" required value={f.v.code} onChange={f.set('code')} error={f.errors.code} placeholder="ENG" hint="Letters and numbers, such as ENG." />
      <TextareaField name="description" label="Description" rows={3} value={f.v.description} onChange={f.set('description')} error={f.errors.description} />
    </FormModal>
  );
}

export function LevelDialog({
  open,
  onClose,
  gradeId,
  gradeName,
  level,
  nextRank,
}: {
  open: boolean;
  onClose: () => void;
  gradeId: string;
  gradeName: string;
  level: Level | null;
  nextRank: number;
}) {
  const { save } = useLevelMutations();
  const toast = useToast();
  const f = useForm(open, { title: level?.title ?? '', rank: String(level?.rank ?? nextRank) });
  function submit() {
    const p = levelForm.safeParse(f.v);
    if (!p.success) return f.setErrors(zodErrors(p.error));
    f.setErrors({});
    const body = level ? { title: p.data.title, rank: Number(p.data.rank) } : { grade_id: gradeId, title: p.data.title, rank: Number(p.data.rank) };
    save.mutate(
      { id: level?.id, body },
      {
        onSuccess: () => {
          toast.success(level ? 'Level saved' : 'Level added', p.data.title);
          onClose();
        },
        onError: (e) => {
          const a = apiErrors(e);
          f.setErrors(a.fields);
          f.setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="career-level"
      title={level ? `Edit level in ${gradeName}` : `Add a level to ${gradeName}`}
      description="Levels are the titles people hold. Order runs from the lowest rank up."
      open={open}
      onClose={onClose}
      onSubmit={submit}
      submitLabel={level ? 'Save level' : 'Add level'}
      loading={save.isPending}
      formError={f.formError}
    >
      <TextField name="title" label="Title" required value={f.v.title} onChange={f.set('title')} error={f.errors.title} placeholder="Senior Engineer" />
      <TextField name="rank" label="Order" required type="number" min={0} value={f.v.rank} onChange={f.set('rank')} error={f.errors.rank} hint="1 is the lowest level on the ladder." />
    </FormModal>
  );
}

export function NoteDialog({
  open,
  onClose,
  family,
  level,
}: {
  open: boolean;
  onClose: () => void;
  family: Family | null;
  level: Level | null;
}) {
  const save = useSaveLevelNote();
  const toast = useToast();
  const f = useForm(open, { note: level?.note ?? '' });
  function submit() {
    if (!family || !level) return;
    if (f.v.note.length > 300) return f.setErrors({ note: 'Keep it to one line, under 300 characters' });
    save.mutate(
      { family_id: family.id, level_id: level.id, note: f.v.note.trim() },
      {
        onSuccess: () => {
          toast.success('Note saved', level.title);
          onClose();
        },
        onError: (e) => {
          const a = apiErrors(e);
          f.setErrors(a.fields);
          f.setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="career-note"
      title={level ? `Note for ${level.title}` : 'Level note'}
      description={family ? `Shown to people in ${family.name} as part of what the next level asks.` : undefined}
      open={open}
      onClose={onClose}
      onSubmit={submit}
      submitLabel="Save note"
      loading={save.isPending}
      formError={f.formError}
    >
      <TextField
        name="note"
        label="What makes this title different"
        value={f.v.note}
        onChange={f.set('note')}
        error={f.errors.note}
        hint="One line. For example: leads a small project without daily direction."
      />
    </FormModal>
  );
}

export function CompetencyDialog({
  open,
  onClose,
  familyId,
  gradeId,
  gradeName,
  competency,
}: {
  open: boolean;
  onClose: () => void;
  familyId: string;
  gradeId: string;
  gradeName: string;
  competency: Competency | null;
}) {
  const { save } = useCompetencyMutations();
  const toast = useToast();
  const f = useForm(open, {
    title: competency?.title ?? '',
    description: competency?.description ?? '',
    example_behaviour: competency?.exampleBehaviour ?? '',
  });
  function submit() {
    const p = competencyForm.safeParse(f.v);
    if (!p.success) return f.setErrors(zodErrors(p.error));
    f.setErrors({});
    const body = competency ? p.data : { family_id: familyId, grade_id: gradeId, ...p.data };
    save.mutate(
      { id: competency?.id, body },
      {
        onSuccess: () => {
          toast.success(competency ? 'Competency saved' : 'Competency added', p.data.title);
          onClose();
        },
        onError: (e) => {
          const a = apiErrors(e);
          f.setErrors(a.fields);
          f.setFormError(a.form);
        },
      },
    );
  }
  return (
    <FormModal
      name="career-competency"
      title={competency ? 'Edit competency' : `Add a competency for ${gradeName}`}
      description="A competency is something people at this grade are expected to do well."
      open={open}
      onClose={onClose}
      onSubmit={submit}
      submitLabel={competency ? 'Save competency' : 'Add competency'}
      loading={save.isPending}
      formError={f.formError}
    >
      <TextField name="title" label="Title" required value={f.v.title} onChange={f.set('title')} error={f.errors.title} placeholder="Owns delivery" />
      <TextareaField name="description" label="Description" rows={3} value={f.v.description} onChange={f.set('description')} error={f.errors.description} />
      <TextareaField name="example_behaviour" label="Example behaviour" rows={3} value={f.v.example_behaviour} onChange={f.set('example_behaviour')} error={f.errors.example_behaviour} hint="What it looks like in practice, in plain words." />
    </FormModal>
  );
}

/** Map the selected people to one family and level. Shows a grade warning first and per person results after. */
export function MapDialog({
  open,
  onClose,
  people,
  onMapped,
}: {
  open: boolean;
  onClose: () => void;
  people: CareerPerson[];
  onMapped?: () => void;
}) {
  const families = useFamilies();
  const grades = useGradeLevels();
  const map = useMapToLadder();
  const toast = useToast();
  const f = useForm(open, { family_id: '', level_id: '' });
  const [results, setResults] = useState<MapResult[] | null>(null);
  useEffect(() => {
    if (open) setResults(null);
  }, [open]);

  const familyOptions = useMemo(
    () => [{ value: '', label: 'Choose a family' }, ...(families.data ?? []).filter((x) => x.active).map((x) => ({ value: x.id, label: x.name }))],
    [families.data],
  );
  const levelOptions = useMemo(
    () => [
      { value: '', label: 'Choose a level' },
      ...(grades.data ?? []).flatMap((g) => g.levels.filter((l) => l.active).map((l) => ({ value: l.id, label: `${l.title} (${g.gradeName})` }))),
    ],
    [grades.data],
  );
  const chosenGrade = (grades.data ?? []).find((g) => g.levels.some((l) => l.id === f.v.level_id));
  const mismatched = chosenGrade ? people.filter((p) => p.grade && p.grade !== chosenGrade.gradeName) : [];
  const nameOf = (id: string, fallback?: string | null) => people.find((p) => p.id === id)?.name ?? fallback ?? id;

  function submit() {
    if (results) return onClose();
    const e: Errors = {};
    if (!f.v.family_id) e.family_id = 'Choose a family';
    if (!f.v.level_id) e.level_id = 'Choose a level';
    if (Object.keys(e).length) return f.setErrors(e);
    f.setErrors({});
    map.mutate(
      { employee_ids: people.map((p) => p.id), family_id: f.v.family_id, level_id: f.v.level_id },
      {
        onSuccess: (r) => {
          setResults(r);
          onMapped?.();
          const ok = r.filter((x) => x.result === 'mapped' || x.result === 'updated').length;
          toast.success(`${ok} of ${r.length} mapped`);
        },
        onError: (err) => {
          const a = apiErrors(err);
          f.setErrors(a.fields);
          f.setFormError(a.form);
        },
      },
    );
  }

  return (
    <FormModal
      name="career-map"
      title="Map to ladder"
      description={`${people.length} ${people.length === 1 ? 'person' : 'people'} selected. Mapping sets their family and level. It does not change grade, pay or title.`}
      open={open}
      onClose={onClose}
      onSubmit={submit}
      submitLabel={results ? 'Done' : 'Map people'}
      loading={map.isPending}
      formError={f.formError}
    >
      {results ? (
        <Table caption="Mapping results" data-testid="list-map-results" minWidth={360} maxHeight={320}>
          <THead>
            <Tr>
              <Th>Person</Th>
              <Th>Result</Th>
            </Tr>
          </THead>
          <TBody>
            {results.map((r) => {
              const m = MAP_RESULT[r.result] ?? { label: r.result, kind: 'neutral' as const };
              return (
                <Tr key={r.employeeId} data-testid="row-map-result">
                  <Td>{nameOf(r.employeeId, r.name)}</Td>
                  <Td>
                    <Chip kind={m.kind}>{m.label}</Chip>
                    {r.warning ? <span data-testid="map-result-warning" className="ml-2 text-xs text-warn">{r.warning}</span> : null}
                  </Td>
                </Tr>
              );
            })}
          </TBody>
        </Table>
      ) : (
        <>
          <SelectField name="family_id" label="Family" required value={f.v.family_id} onChange={f.set('family_id')} options={familyOptions} error={f.errors.family_id} />
          <SelectField name="level_id" label="Level" required value={f.v.level_id} onChange={f.set('level_id')} options={levelOptions} error={f.errors.level_id} />
          {mismatched.length > 0 ? (
            <div data-testid="map-grade-warning" role="status" className="rounded-ctl bg-warn-bg px-3 py-2 text-[13px] text-warn">
              <p className="font-bold">
                {mismatched.length} of {people.length} {mismatched.length === 1 ? 'person is' : 'people are'} not in grade {chosenGrade?.gradeName}.
              </p>
              <p className="mt-0.5">
                {mismatched.map((p) => `${p.name} (${p.grade})`).join(', ')}. You can still map them. Check the level is right.
              </p>
            </div>
          ) : null}
        </>
      )}
    </FormModal>
  );
}
