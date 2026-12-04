import { Chip } from '@/components/ui/Chip';
import { Panel } from '@/components/ui/Card';
import { formatDateTime } from '@/lib/format';
import { eventKind, eventLabel, type RunEvent } from '@/features/admin-payroll/schemas';

/** Everything that happened to a run, oldest first. Notes carry the detail, e.g. how many lines were held. */
export function RunTimeline({ events }: { events: RunEvent[] }) {
  return (
    <Panel title="Timeline" headingLevel={3}>
      {events.length === 0 ? (
        <p data-testid="timeline-empty" className="text-[13px] text-muted">
          Nothing has happened to this run yet.
        </p>
      ) : (
        <ol className="space-y-3" aria-label="Run timeline" data-testid="run-timeline">
          {events.map((e, i) => (
            <li key={e.id ?? i} data-testid="row-run-event" data-action={e.action} className="text-sm">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Chip kind={eventKind(e.action)}>{eventLabel(e.action)}</Chip>
                <time className="text-xs text-muted" dateTime={e.created_at ?? undefined}>
                  {e.created_at ? formatDateTime(e.created_at) : ''}
                </time>
              </div>
              {e.actor_name ? <p className="mt-1 text-[13px] font-semibold">{e.actor_name}</p> : null}
              {e.note ? <p className="text-[13px] text-muted">{e.note}</p> : null}
            </li>
          ))}
        </ol>
      )}
    </Panel>
  );
}
