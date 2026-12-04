'use client';

import { useState } from 'react';
import { z } from 'zod';
import { Button, useToast } from '@/components/ui';
import {
  CheckField,
  FormModal,
  Fld,
  PickField,
  SelectField,
  TextField,
  TextareaField,
  apiErrors,
  zodErrors,
  type Errors,
} from '@/components/admin/ops/forms';
import { FileInput } from '@/components/admin/ops/FileInput';
import { PersonPicker } from '@/components/admin/ops/pickers';
import { SearchableSelect } from '@/components/ui';
import { COURSE_CONTENT_RULE } from '@/features/ops/files';
import { resolvePerson, useEntities, useRoles, type PersonRef } from '@/features/ops/lookups';
import { useDepartmentNodes } from '@/features/refs/hooks';
import { useAssignCourse, useCreateCourse, type Course } from '@/features/courses';

interface Q {
  text: string;
  options: string[];
  correct: string; // 1-based index as string
}
const blankQ = (): Q => ({ text: '', options: ['', ''], correct: '1' });

const courseSchemaForm = z.object({
  title: z.string().trim().min(1, 'Enter a course title').max(160),
  description: z.string().max(2000),
  category: z.string().max(80),
  pass_mark: z.coerce.number().int().min(1, 'Between 1 and 100').max(100, 'Between 1 and 100'),
});

export function CourseDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const create = useCreateCourse();
  const toast = useToast();
  const [v, setV] = useState({
    title: '',
    description: '',
    category: 'Compliance',
    pass_mark: '80',
    cert: '12',
  });
  const [file, setFile] = useState<File | null>(null);
  const [qs, setQs] = useState<Q[]>([]);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');

  function close() {
    setV({ title: '', description: '', category: 'Compliance', pass_mark: '80', cert: '12' });
    setFile(null);
    setQs([]);
    setErrors({});
    setFormError('');
    onClose();
  }

  function submit() {
    const r = courseSchemaForm.safeParse(v);
    const errs: Errors = r.success ? {} : zodErrors(r.error);
    if (errors['content-file']) errs['content-file'] = errors['content-file'];
    qs.forEach((q, i) => {
      const filled = q.options.map((o) => o.trim()).filter(Boolean);
      const n = qs.length > 1 ? ` ${i + 1}` : '';
      if (!q.text.trim()) errs.question = `Enter question${n} text`;
      else if (filled.length < 2) errs.question = `Question${n} needs at least two answers`;
      else if (!q.options[Number(q.correct) - 1]?.trim())
        errs.question = `Pick a correct answer for question${n}`;
    });
    setErrors(errs);
    if (Object.keys(errs).length || !r.success) return;
    create.mutate(
      {
        file,
        course: {
          title: r.data.title,
          description: r.data.description,
          category: r.data.category,
          pass_mark: r.data.pass_mark,
          certificate_months: v.cert ? Number(v.cert) : null,
          questions: qs.map((q) => ({
            text: q.text.trim(),
            options: q.options
              .map((o, i) => ({ text: o.trim(), is_correct: Number(q.correct) === i + 1 }))
              .filter((o) => o.text),
          })),
        },
      },
      {
        onSuccess: () => {
          toast.success('Course saved as draft', r.data.title);
          close();
        },
        onError: (e) => {
          const a = apiErrors(e);
          setErrors((p) => ({ ...p, ...a.fields }));
          setFormError(a.form);
        },
      },
    );
  }

  const setQ = (i: number, f: Partial<Q>) => setQs((l) => l.map((q, j) => (j === i ? { ...q, ...f } : q)));

  return (
    <FormModal
      name="course"
      title="New course"
      description="Upload content, add a quiz, then publish and assign."
      open={open}
      onClose={close}
      onSubmit={submit}
      submitLabel="Save draft"
      loading={create.isPending}
      formError={formError}
    >
      <TextField
        name="title"
        label="Course title"
        required
        value={v.title}
        onChange={(title) => setV({ ...v, title })}
        error={errors.title}
      />
      <TextareaField
        name="description"
        label="Description"
        rows={3}
        value={v.description}
        onChange={(description) => setV({ ...v, description })}
        error={errors.description}
      />
      <div className="grid gap-4 sm:grid-cols-3">
        <SelectField
          name="category"
          label="Category"
          value={v.category}
          onChange={(category) => setV({ ...v, category })}
          options={['Compliance', 'Security', 'Operations', 'Leadership', 'Onboarding'].map((x) => ({
            value: x,
            label: x,
          }))}
        />
        <TextField
          name="pass_mark"
          label="Pass mark (%)"
          type="number"
          min={1}
          max={100}
          value={v.pass_mark}
          onChange={(pass_mark) => setV({ ...v, pass_mark })}
          error={errors.pass_mark}
        />
        <SelectField
          name="certificate_months"
          label="Certificate valid for"
          value={v.cert}
          onChange={(cert) => setV({ ...v, cert })}
          options={[
            { value: '', label: 'No certificate' },
            { value: '6', label: '6 months' },
            { value: '12', label: '12 months' },
            { value: '24', label: '24 months' },
          ]}
        />
      </div>
      <FileInput
        name="content-file"
        label="Course content"
        rule={COURSE_CONTENT_RULE}
        hint={COURSE_CONTENT_RULE.label}
        file={file}
        onFile={setFile}
        error={errors['content-file']}
        onError={(m) => setErrors((p) => ({ ...p, 'content-file': m ?? '' }))}
      />
      <fieldset className="space-y-3 rounded-xl border border-line p-4">
        <legend className="px-1 text-[13px] font-bold">Quiz</legend>
        {qs.length === 0 ? (
          <p className="text-sm text-muted">No quiz yet. Add a question to require a pass mark.</p>
        ) : null}
        {qs.map((q, i) => (
          <div key={i} className="space-y-3 rounded-lg bg-page p-3">
            <TextField
              name="question"
              label={`Question ${i + 1}`}
              value={q.text}
              onChange={(text) => setQ(i, { text })}
            />
            {q.options.map((o, k) => (
              <TextField
                key={k}
                name={`option_${k + 1}`}
                label={`Answer ${k + 1}`}
                value={o}
                onChange={(t) => setQ(i, { options: q.options.map((x, m) => (m === k ? t : x)) })}
              />
            ))}
            <div className="flex flex-wrap items-end gap-3">
              <SelectField
                name="correct"
                label="Correct answer"
                value={q.correct}
                onChange={(correct) => setQ(i, { correct })}
                options={q.options.map((_, k) => ({ value: String(k + 1), label: `Answer ${k + 1}` }))}
              />
              {q.options.length < 5 ? (
                <Button size="sm" variant="outline" onClick={() => setQ(i, { options: [...q.options, ''] })}>
                  Add answer
                </Button>
              ) : null}
              <Button size="sm" variant="ghost" onClick={() => setQs((l) => l.filter((_, j) => j !== i))}>
                Remove question
              </Button>
            </div>
          </div>
        ))}
        {errors.question ? (
          <p role="alert" data-testid="error-question" className="text-xs font-semibold text-bad">
            {errors.question}
          </p>
        ) : null}
        <Button
          size="sm"
          variant="outline"
          icon="plus"
          data-testid="btn-add-question"
          onClick={() => setQs((l) => [...l, blankQ()])}
        >
          Add question
        </Button>
      </fieldset>
    </FormModal>
  );
}

const TARGETS = [
  { value: 'person', label: 'A person' },
  { value: 'department', label: 'A department' },
  { value: 'entity', label: 'An entity' },
  { value: 'role', label: 'A role' },
];

export function AssignDialog({ course, onClose }: { course: Course | null; onClose: () => void }) {
  const assign = useAssignCourse();
  const toast = useToast();
  const dept = useDepartmentNodes();
  const ent = useEntities();
  const roles = useRoles();
  const [type, setType] = useState<'person' | 'department' | 'entity' | 'role'>('department');
  const [target, setTarget] = useState('');
  const [picked, setPicked] = useState<PersonRef | null>(null);
  const [due, setDue] = useState('');
  const [mandatory, setMandatory] = useState(true);
  const [errors, setErrors] = useState<Errors>({});
  const [formError, setFormError] = useState('');
  const [busy, setBusy] = useState(false);

  function close() {
    setTarget('');
    setPicked(null);
    setDue('');
    setErrors({});
    setFormError('');
    onClose();
  }
  const lookup =
    type === 'entity'
        ? ent.data
        : type === 'role'
          ? roles.data
          : undefined;

  const targetLabel =
    type === 'department'
      ? (dept.data?.find((d) => d.id === target)?.path ?? target)
      : type === 'entity'
        ? (ent.data?.find((e) => e.id === target)?.name ?? target)
        : target.trim();

  async function submit() {
    if (!course) return;
    const errs: Errors = {};
    if (!target.trim()) errs.target = 'Choose who to assign this to';
    if (due && due < new Date().toISOString().slice(0, 10)) errs.due = 'Due date cannot be in the past';
    let targetId: string | undefined;
    if (!errs.target) {
      if (type === 'person') {
        setBusy(true);
        const r = await resolvePerson(target, picked).catch(() => ({
          error: 'Could not look up that person',
        }));
        setBusy(false);
        if ('error' in r) errs.target = r.error;
        else targetId = r.person.id;
      } else if (type === 'department' || type === 'entity') {
        // The pickers store ids, so two departments with the same name can never be confused.
        targetId = target;
      } else if (lookup && lookup.length > 0) {
        const m = lookup.find((x) => x.name.toLowerCase() === target.trim().toLowerCase());
        if (m) targetId = m.id;
        else errs.target = `No ${type} called "${target.trim()}"`;
      }
    }
    setErrors(errs);
    if (Object.keys(errs).length) return;
    assign.mutate(
      {
        course_id: course.id,
        target_type: type,
        ...(targetId ? { target_id: targetId } : {}),
        ...(type === 'department' || type === 'entity' ? {} : { target_name: target.trim() }),
        due_date: due || null,
        mandatory,
      },
      {
        onSuccess: () => {
          toast.success('Course assigned', `${course.title} assigned to ${targetLabel}`);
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
      name="assign-course"
      title={`Assign ${course?.title ?? 'course'}`}
      description="People get an email and a task on their learning page."
      open={course !== null}
      onClose={close}
      onSubmit={() => void submit()}
      submitLabel="Assign and notify"
      loading={assign.isPending || busy}
      formError={formError}
    >
      <SelectField
        name="target_type"
        label="Assign to"
        value={type}
        onChange={(t) => {
          setType(t as typeof type);
          setTarget('');
          setPicked(null);
        }}
        options={TARGETS}
      />
      {type === 'person' ? (
        <PersonPicker
          name="target"
          label="Person"
          required
          value={target}
          onChange={setTarget}
          onPick={setPicked}
          error={errors.target}
        />
      ) : (
        <>
          {type === 'role' ? (
            <Fld name="target" label="Role" required error={errors.target}>
              {(p) => (
                <SearchableSelect
                  {...p}
                  name="target"
                  value={target}
                  onChange={setTarget}
                  required
                  placeholder="Select a role"
                  options={(roles.data ?? []).map((r) => ({ value: r.name, label: r.name }))}
                  loading={roles.isLoading}
                />
              )}
            </Fld>
          ) : (
            <PickField
              kind={type === 'department' ? 'department' : 'entity'}
              valueKey="id"
              name="target"
              label={type === 'department' ? 'Department' : 'Entity'}
              required
              value={target}
              onChange={setTarget}
              error={errors.target}
            />
          )}
        </>
      )}
      <TextField name="due" label="Due date" type="date" value={due} onChange={setDue} error={errors.due} />
      <CheckField
        name="mandatory"
        label="Mandatory"
        description="Mandatory courses count toward compliance and trigger reminders."
        checked={mandatory}
        onChange={setMandatory}
      />
    </FormModal>
  );
}
