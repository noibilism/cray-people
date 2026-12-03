'use client';

import { useEffect, useState, type ReactNode } from 'react';

/** Starts MSW in the browser when NEXT_PUBLIC_API_MOCKING=enabled. Never ships handlers otherwise. */
export function MockProvider({ children }: { children: ReactNode }) {
  const enabled = process.env.NEXT_PUBLIC_API_MOCKING === 'enabled';
  const [ready, setReady] = useState(!enabled);
  useEffect(() => {
    if (!enabled) return;
    let alive = true;
    import('@/mocks/browser').then(async (m) => {
      await m.worker.start({ onUnhandledRequest: 'bypass', quiet: true });
      if (alive) setReady(true);
    });
    return () => {
      alive = false;
    };
  }, [enabled]);
  return ready ? <>{children}</> : null;
}
