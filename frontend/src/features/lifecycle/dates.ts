const DAY = 86_400_000;

/** Parse a YYYY-MM-DD (or ISO) date as a UTC calendar day; null when invalid. */
export function dayOf(s: string | null | undefined): number | null {
  if (!s) return null;
  const t = Date.parse(s.length === 10 ? `${s}T00:00:00Z` : s);
  return Number.isNaN(t) ? null : Math.floor(t / DAY) * DAY;
}

export function daysUntil(start: string | null | undefined, now: Date = new Date()): number | null {
  const d = dayOf(start);
  if (d === null) return null;
  const today = Math.floor(now.getTime() / DAY) * DAY;
  return Math.round((d - today) / DAY);
}

/** Joiner rule: accounts created 3 days before start (suspended), activated at 08:00 on the start date. */
export function joinerSchedule(start: string | null | undefined) {
  const d = dayOf(start);
  if (d === null) return null;
  return {
    createOn: new Date(d - 3 * DAY).toISOString().slice(0, 10),
    activateOn: new Date(d).toISOString().slice(0, 10),
    activateAt: '08:00',
  };
}

export function startLabel(start: string | null | undefined, now: Date = new Date()): string {
  const n = daysUntil(start, now);
  if (n === null) return 'No start date';
  if (n === 0) return 'Starts today';
  if (n === 1) return 'Starts tomorrow';
  if (n > 1) return `Starts in ${n} days`;
  return `Started ${-n} day${n === -1 ? '' : 's'} ago`;
}
