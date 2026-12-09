import { Chip, EmptyState, Panel } from '@/components/ui';
import { cn } from '@/lib/cn';
import type { Career } from '@/features/career/schemas';

/** Vertical stepper: lowest level at the bottom, the current level highlighted. */
export function LadderStepper({ career, title = 'Your ladder', label = 'Levels in your ladder' }: { career: Career; title?: string; label?: string }) {
  // The API may not send the whole ladder: fall back to where you are and the next step.
  const ladder =
    career.ladder.length > 0
      ? career.ladder
      : [
          ...(career.level ? [{ id: 'current', title: career.level, grade: career.grade ?? '', rank: 1, current: true }] : []),
          ...(career.nextLevel ? [{ id: 'next', title: career.nextLevel, grade: '', rank: 2, current: false }] : []),
        ];
  const steps = [...ladder].reverse();
  // The API flags the person's own step; without a flag (older answers, fallback) match on the title.
  const flagged = ladder.findIndex((l) => 'current' in l && l.current === true);
  const curIdx = flagged >= 0 ? flagged : ladder.findIndex((l) => l.title === career.level);
  return (
    <Panel title={title} description={career.family ? `${career.family} levels, lowest at the bottom` : undefined}>
      {steps.length === 0 ? (
        <p className="text-sm text-muted">No levels to show yet.</p>
      ) : (
        <ol data-testid="ladder" aria-label={label} className="relative space-y-0">
          {steps.map((s, i) => {
            const idx = ladder.length - 1 - i;
            const current = idx === curIdx;
            const past = curIdx >= 0 && idx < curIdx;
            return (
              <li
                key={s.id}
                data-testid="ladder-step"
                data-current={current ? 'true' : 'false'}
                aria-current={current ? 'step' : undefined}
                className="flex gap-3"
              >
                <div className="flex w-5 flex-none flex-col items-center">
                  <span
                    aria-hidden="true"
                    className={cn(
                      'mt-1.5 h-3.5 w-3.5 flex-none rounded-full border-2',
                      current ? 'border-royal bg-royal' : past ? 'border-royal bg-white' : 'border-line bg-white',
                    )}
                  />
                  {i < steps.length - 1 ? <span aria-hidden="true" className="w-px flex-1 bg-line" /> : null}
                </div>
                <div className={cn('flex-1 pb-4', current && 'font-extrabold')}>
                  <p className="text-sm">
                    {s.title}
                    {current ? (
                      <Chip kind="yellow" className="ml-2">
                        You are here
                      </Chip>
                    ) : null}
                  </p>
                  {s.grade ? <p className="text-xs font-normal text-muted">Grade {s.grade}</p> : null}
                </div>
              </li>
            );
          })}
        </ol>
      )}
    </Panel>
  );
}

/** What the next level asks: competencies with example behaviour, and the note on what makes the title different. */
export function NextLevelAsks({ career }: { career: Career }) {
  if (!career.nextLevel)
    return (
      <Panel title="What the next level asks">
        <EmptyState
          icon="star"
          title="You are at the top of this ladder"
          description="There is no next level to show. Talk to your manager about growing in your current role."
        />
      </Panel>
    );
  return (
    <Panel title="What the next level asks" description={`Next level: ${career.nextLevel}`}>
      <div data-testid="next-level">
        {career.levelNoteNext ? (
          <p data-testid="next-level-note" className="mb-4 rounded-ctl bg-tint px-3 py-2 text-[13px] font-semibold text-royal">
            {career.levelNoteNext}
          </p>
        ) : null}
        {career.competenciesNext.length === 0 ? (
          <p className="text-sm text-muted">HR has not written the skills for this level yet.</p>
        ) : (
          <ul className="space-y-4">
            {career.competenciesNext.map((c) => (
              <li key={c.id} data-testid="competency">
                <p className="text-sm font-extrabold">{c.title}</p>
                {c.description ? <p className="mt-0.5 text-sm text-muted">{c.description}</p> : null}
                {c.exampleBehaviour ? (
                  <p className="mt-1 text-[13px]">
                    <span className="font-bold">What it looks like: </span>
                    {c.exampleBehaviour}
                  </p>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </div>
    </Panel>
  );
}
