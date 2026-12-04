'use client';

import { useEffect, useState, type ReactNode } from 'react';

/** Starts MSW in the browser when NEXT_PUBLIC_API_MOCKING=enabled. Never ships handlers otherwise. */
export function MockProvider({ children }: { children: ReactNode }) {
  const enabled = process.env.NODE_ENV !== 'production' && process.env.NEXT_PUBLIC_API_MOCKING === 'enabled';
  const [ready, setReady] = useState(!enabled);
  useEffect(() => {
    let alive = true;
    // SEC-012: the NODE_ENV test sits directly around the import so the bundler drops the whole branch, and the MSW
    // chunk with it, from a production build. A condition held in a variable is not enough: the chunk is still emitted.
    if (process.env.NODE_ENV !== 'production' && process.env.NEXT_PUBLIC_API_MOCKING === 'enabled') {
      import('@/mocks/browser').then(async (m) => {
        await m.worker.start({ onUnhandledRequest: 'bypass', quiet: true });
        if (alive) setReady(true);
      });
    }
    return () => {
      alive = false;
    };
  }, []);
  return ready ? <>{children}</> : null;
}
