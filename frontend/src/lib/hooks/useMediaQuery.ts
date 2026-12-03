'use client';

import { useSyncExternalStore } from 'react';

/**
 * Subscribes to a CSS media query. `serverValue` is used for SSR and the first hydration pass, then the real value
 * takes over without a hydration mismatch.
 */
export function useMediaQuery(query: string, serverValue = true): boolean {
  return useSyncExternalStore(
    (notify) => {
      const mq = window.matchMedia(query);
      mq.addEventListener('change', notify);
      return () => mq.removeEventListener('change', notify);
    },
    () => window.matchMedia(query).matches,
    () => serverValue,
  );
}

/** Matches the Tailwind `md` breakpoint (768px) where the employee shell switches to the app layout. */
export const useIsDesktop = () => useMediaQuery('(min-width: 768px)');
