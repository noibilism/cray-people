import { cn } from '@/lib/cn';
import { Icon } from './Icon';

export function Stepper({
  steps,
  current,
  className,
}: {
  steps: string[];
  current: number;
  className?: string;
}) {
  return (
    <ol className={cn('flex flex-wrap items-center gap-x-2 gap-y-3', className)} aria-label="Progress">
      {steps.map((s, i) => {
        const done = i < current;
        const on = i === current;
        return (
          <li key={s} className="flex items-center gap-2" aria-current={on ? 'step' : undefined}>
            <span
              className={cn(
                'flex h-7 w-7 flex-none items-center justify-center rounded-full text-xs font-extrabold',
                done ? 'bg-royal text-white' : on ? 'bg-yellow text-navy' : 'bg-soft text-muted',
              )}
            >
              {done ? <Icon name="check" size={14} strokeWidth={3} /> : i + 1}
            </span>
            <span className={cn('text-sm', on ? 'font-extrabold' : 'font-semibold text-muted')}>
              {s}
              <span className="sr-only">{done ? ' (completed)' : on ? ' (current step)' : ''}</span>
            </span>
            {i < steps.length - 1 ? <span aria-hidden="true" className="mx-1 h-px w-8 bg-line" /> : null}
          </li>
        );
      })}
    </ol>
  );
}
