import { useSyncExternalStore } from 'react';

/** Only same-site paths are followed from API-provided links (no open redirects, no javascript: URLs). */
export function internalHref(href: string | null | undefined): string | null {
  if (!href) return null;
  if (!href.startsWith('/') || href.startsWith('//') || href.includes('\\')) return null;
  return href;
}

/** Time-of-day greeting in the tenant time zone (Africa/Lagos by default). */
export function greeting(now: Date = new Date(), tz = 'Africa/Lagos'): string {
  const hour = Number(
    new Intl.DateTimeFormat('en-GB', { hour: '2-digit', hour12: false, timeZone: tz }).format(now),
  );
  if (hour < 12) return 'Good morning';
  if (hour < 17) return 'Good afternoon';
  return 'Good evening';
}

export function longDate(now: Date = new Date(), tz = 'Africa/Lagos'): string {
  return new Intl.DateTimeFormat('en-GB', {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    timeZone: tz,
  }).format(now);
}

export function firstName(name: string | null | undefined): string {
  return (name ?? '').trim().split(/\s+/)[0] || 'there';
}

const subscribePhone = (cb: () => void) => {
  if (typeof window.matchMedia !== 'function') return () => undefined;
  const mq = window.matchMedia('(max-width: 767px)');
  mq.addEventListener('change', cb);
  return () => mq.removeEventListener('change', cb);
};
/** True below the 768px phone breakpoint. Server and first paint report false. */
export function useIsPhone(): boolean {
  return useSyncExternalStore(
    subscribePhone,
    () => (typeof window.matchMedia === 'function' ? window.matchMedia('(max-width: 767px)').matches : false),
    () => false,
  );
}

/** Lenient id: backends may send numbers. */
export const toId = (v: unknown): string => String(v);

/** Same-site path or https URL; anything else (javascript:, data:, http:) is dropped. */
export function safeUrl(url: string | null | undefined): string | null {
  if (!url) return null;
  if (internalHref(url)) return url;
  try {
    return new URL(url).protocol === 'https:' ? url : null;
  } catch {
    return null;
  }
}
