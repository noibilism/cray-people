'use client';

import { useEffect, useMemo, useState } from 'react';
import { Button, Chip, EmptyState, Panel, Skeleton, useToast } from '@/components/ui';
import { ConfirmDialog } from '@/components/admin/ops/forms';
import { QueryBoundary } from '@/components/admin/ops/QueryBoundary';
import { Can } from '@/lib/auth/context';
import { errorMessage } from '@/lib/errors';
import {
  useCompetencies,
  useCompetencyMutations,
  useFamilies,
  useFamilyMutations,
  useGradeLevels,
  useLevelNotes,
} from '@/features/career/hooks';
import type { Competency, Family, GradeLevels, Level } from '@/features/career/schemas';
import { CompetencyDialog, FamilyDialog, LevelDialog, NoteDialog } from './CareerDialogs.lazy';

function FamiliesList({ families, selected, onSelect }: { families: Family[]; selected: string; onSelect: (id: string) => void }) {
  const { save } = useFamilyMutations();
  const toast = useToast();
  const [edit, setEdit] = useState<{ open: boolean; family: Family | null }>({ open: false, family: null });
  const [archiving, setArchiving] = useState<Family | null>(null);
  const [err, setErr] = useState('');
  return (
    <Panel
      title="Job families"
      description="A family is a line of work with its own ladder."
      actions={
        <Can permission="career:manage">
          <Button size="sm" icon="plus" data-testid="btn-add-family" onClick={() => setEdit({ open: true, family: null })}>
            Add family
          </Button>
        </Can>
      }
    >
      {families.length === 0 ? (
        <div data-testid="empty-families">
          <EmptyState
            icon="flag"
            title="Start with a job family"
            description="Add a family such as Engineering or Operations. Then add levels to your grades and the skills each grade needs."
          />
        </div>
      ) : (
        <ul data-testid="list-families" className="divide-y divide-soft">
          {families.map((f) => (
            <li key={f.id} data-testid="row-family" className="flex flex-wrap items-center gap-3 py-3">
              <button
                type="button"
                data-testid="btn-select-family"
                aria-pressed={f.id === selected}
                onClick={() => onSelect(f.id)}
                className="min-w-0 flex-1 basis-40 text-left"
              >
                <span className="block break-words text-sm font-extrabold">
                  {f.name}
                  {f.code ? <span className="ml-2 text-xs font-bold text-muted">{f.code}</span> : null}
                </span>
                {f.description ? <span className="block text-[13px] text-muted">{f.description}</span> : null}
              </button>
              {f.id === selected ? <Chip kind="info">Editing ladder</Chip> : null}
              {f.active ? null : <Chip kind="neutral">Archived</Chip>}
              <Can permission="career:manage">
                <div className="flex gap-1.5">
                  <Button size="sm" variant="outline" data-testid="btn-edit-family" aria-label={`Edit ${f.name}`} onClick={() => setEdit({ open: true, family: f })}>
                    Edit
                  </Button>
                  {f.active ? (
                    <Button size="sm" variant="ghost" data-testid="btn-archive-family" aria-label={`Archive ${f.name}`} onClick={() => setArchiving(f)}>
                      Archive
                    </Button>
                  ) : (
                    <Button
                      size="sm"
                      variant="ghost"
                      data-testid="btn-restore-family"
                      aria-label={`Restore ${f.name}`}
                      onClick={() =>
                        save.mutate(
                          { id: f.id, body: { active: true } },
                          { onError: (e) => toast.error('Could not restore the family', errorMessage(e)) },
                        )
                      }
                    >
                      Restore
                    </Button>
                  )}
                </div>
              </Can>
            </li>
          ))}
        </ul>
      )}
      <FamilyDialog open={edit.open} family={edit.family} onClose={() => setEdit((s) => ({ ...s, open: false }))} />
      <ConfirmDialog
        open={archiving !== null}
        danger={false}
        title="Archive this family?"
        body={<>{archiving?.name} stays on the people already mapped to it, but cannot be chosen for anyone new.</>}
        confirmLabel="Archive family"
        loading={save.isPending}
        error={err}
        onClose={() => {
          setArchiving(null);
          setErr('');
        }}
        onConfirm={() =>
          archiving &&
          save.mutate(
            { id: archiving.id, body: { active: false } },
            {
              onSuccess: () => {
                toast.success('Family archived', archiving.name);
                setArchiving(null);
              },
              onError: (e) => setErr(errorMessage(e)),
            },
          )
        }
      />
    </Panel>
  );
}

function CompetencyList({ family, grade }: { family: Family; grade: GradeLevels }) {
  const q = useCompetencies(family.id, grade.gradeId);
  const { remove } = useCompetencyMutations();
  const toast = useToast();
  const [edit, setEdit] = useState<{ open: boolean; c: Competency | null }>({ open: false, c: null });
  const [deleting, setDeleting] = useState<Competency | null>(null);
  const [err, setErr] = useState('');
  return (
    <div data-testid="competencies" className="mt-4 border-t border-line pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-extrabold">
          Competencies for {family.name} at {grade.gradeName}
        </h4>
        <Can permission="career:manage">
          <Button size="sm" variant="outline" icon="plus" data-testid="btn-add-competency" onClick={() => setEdit({ open: true, c: null })}>
            Add competency
          </Button>
        </Can>
      </div>
      <div className="mt-2">
        <QueryBoundary
          query={q}
          rows={2}
          isEmpty={(d) => d.length === 0}
          empty={{
            title: 'No competencies yet',
            description: 'Add the skills people at this grade are expected to show, each with an example of good behaviour.',
            icon: 'star',
          }}
        >
          {(rows) => (
            <ul className="divide-y divide-soft">
              {rows.map((c) => (
                <li key={c.id} data-testid="row-competency" className="flex flex-wrap items-start gap-3 py-3">
                  <div className="min-w-0 flex-1 basis-56">
                    <p className="text-sm font-extrabold">{c.title}</p>
                    {c.description ? <p className="text-[13px] text-muted">{c.description}</p> : null}
                    {c.exampleBehaviour ? (
                      <p className="mt-0.5 text-[13px]">
                        <span className="font-bold">Example: </span>
                        {c.exampleBehaviour}
                      </p>
                    ) : null}
                  </div>
                  <Can permission="career:manage">
                    <div className="flex gap-1.5">
                      <Button size="sm" variant="outline" data-testid="btn-edit-competency" aria-label={`Edit ${c.title}`} onClick={() => setEdit({ open: true, c })}>
                        Edit
                      </Button>
                      <Button size="sm" variant="ghost" data-testid="btn-delete-competency" aria-label={`Delete ${c.title}`} onClick={() => setDeleting(c)}>
                        Delete
                      </Button>
                    </div>
                  </Can>
                </li>
              ))}
            </ul>
          )}
        </QueryBoundary>
      </div>
      <CompetencyDialog
        open={edit.open}
        competency={edit.c}
        familyId={family.id}
        gradeId={grade.gradeId}
        gradeName={grade.gradeName}
        onClose={() => setEdit((s) => ({ ...s, open: false }))}
      />
      <ConfirmDialog
        open={deleting !== null}
        title="Delete this competency?"
        body={<>{deleting?.title} will no longer show to people at this grade.</>}
        confirmLabel="Delete competency"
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
              toast.success('Competency deleted');
              setDeleting(null);
            },
            onError: (e) => setErr(errorMessage(e)),
          })
        }
      />
    </div>
  );
}

function GradeBand({ family, grade, notes }: { family: Family; grade: GradeLevels; notes: Record<string, string> }) {
  const [level, setLevel] = useState<{ open: boolean; level: Level | null }>({ open: false, level: null });
  const [note, setNote] = useState<{ open: boolean; level: Level | null }>({ open: false, level: null });
  const nextRank = Math.max(0, ...grade.levels.map((l) => l.rank)) + 1;
  return (
    <Panel
      title={`Grade ${grade.gradeName}`}
      description="Levels run from the lowest rank up."
      actions={
        <Can permission="career:manage">
          <Button size="sm" icon="plus" data-testid="btn-add-level" onClick={() => setLevel({ open: true, level: null })}>
            Add level
          </Button>
        </Can>
      }
    >
      <div data-testid="grade-band" data-grade={grade.gradeName}>
        {grade.levels.length === 0 ? (
          <p data-testid="empty-levels" className="text-sm text-muted">
            No levels in this grade yet. Add the titles people hold here, such as Engineer I.
          </p>
        ) : (
          <ul className="divide-y divide-soft">
            {grade.levels.map((l) => (
              <li key={l.id} data-testid="row-level" className="flex flex-wrap items-center gap-3 py-2.5">
                <span className="w-8 flex-none text-xs font-bold text-muted" aria-label={`Order ${l.rank}`}>
                  {l.rank}
                </span>
                <div className="min-w-0 flex-1 basis-48">
                  <p className="text-sm font-extrabold">
                    {l.title}
                    {l.active ? null : <Chip kind="neutral" className="ml-2">Inactive</Chip>}
                  </p>
                  <p data-testid="level-note" className="text-[13px] text-muted">
                    {notes[l.id] || l.note ? notes[l.id] || l.note : 'No note yet. Say in one line what makes this title different.'}
                  </p>
                </div>
                <Can permission="career:manage">
                  <div className="flex gap-1.5">
                    <Button size="sm" variant="outline" data-testid="btn-edit-level" aria-label={`Edit ${l.title}`} onClick={() => setLevel({ open: true, level: l })}>
                      Edit
                    </Button>
                    <Button size="sm" variant="ghost" data-testid="btn-edit-note" aria-label={`Edit note for ${l.title}`} onClick={() => setNote({ open: true, level: { ...l, note: notes[l.id] ?? l.note } })}>
                      Note
                    </Button>
                  </div>
                </Can>
              </li>
            ))}
          </ul>
        )}
        <CompetencyList family={family} grade={grade} />
      </div>
      <LevelDialog
        open={level.open}
        level={level.level}
        gradeId={grade.gradeId}
        gradeName={grade.gradeName}
        nextRank={nextRank}
        onClose={() => setLevel((s) => ({ ...s, open: false }))}
      />
      <NoteDialog open={note.open} family={family} level={note.level} onClose={() => setNote((s) => ({ ...s, open: false }))} />
    </Panel>
  );
}

export function LaddersPanel() {
  const families = useFamilies();
  const [selected, setSelected] = useState('');
  const list = useMemo(() => families.data ?? [], [families.data]);
  useEffect(() => {
    if (!list.some((f) => f.id === selected)) setSelected((list.find((f) => f.active) ?? list[0])?.id ?? '');
  }, [list, selected]);
  const family = list.find((f) => f.id === selected) ?? null;
  const grades = useGradeLevels(selected);
  const noteRows = useLevelNotes(selected);
  const notes = useMemo(() => Object.fromEntries((noteRows.data ?? []).map((n) => [n.levelId, n.note])), [noteRows.data]);
  return (
    <div data-testid="panel-ladders-body" className="space-y-5">
      <QueryBoundary query={families} skeleton={<Skeleton className="h-40" />}>
        {(rows) => <FamiliesList families={rows} selected={selected} onSelect={setSelected} />}
      </QueryBoundary>
      {family ? (
        <section aria-label={`${family.name} ladder`} className="space-y-4">
          <h2 className="text-[17px] font-extrabold">{family.name} ladder</h2>
          <QueryBoundary
            query={grades}
            skeleton={<Skeleton className="h-40" />}
            isEmpty={(d) => d.length === 0}
            empty={{
              title: 'No grades yet',
              description: 'Levels sit inside grade bands. Add your grades in Settings first, then come back to add levels.',
              icon: 'lib',
            }}
          >
            {(rows) => (
              <div className="space-y-4">
                {rows.filter((g) => g.levels.length > 0).map((g) => (
                  <GradeBand key={g.gradeId} family={family} grade={g} notes={notes} />
                ))}
                {rows.some((g) => g.levels.length === 0) ? (
                  <details data-testid="empty-grades" className="rounded-card border border-line bg-white px-4 py-3">
                    <summary className="cursor-pointer text-sm font-bold">
                      {rows.filter((g) => g.levels.length === 0).length} grades have no levels yet
                    </summary>
                    <div className="mt-4 space-y-4">
                      {rows.filter((g) => g.levels.length === 0).map((g) => (
                        <GradeBand key={g.gradeId} family={family} grade={g} notes={notes} />
                      ))}
                    </div>
                  </details>
                ) : null}
              </div>
            )}
          </QueryBoundary>
        </section>
      ) : null}
    </div>
  );
}
