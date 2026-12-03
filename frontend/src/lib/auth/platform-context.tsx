'use client';

import { createContext, useContext, type ReactNode } from 'react';
import type { PlatformAdmin } from '@/lib/schemas';

const Ctx = createContext<PlatformAdmin | null>(null);

export function PlatformSessionProvider({ admin, children }: { admin: PlatformAdmin; children: ReactNode }) {
  return <Ctx.Provider value={admin}>{children}</Ctx.Provider>;
}

export function usePlatformAdmin(): PlatformAdmin {
  const v = useContext(Ctx);
  if (!v) throw new Error('usePlatformAdmin must be used inside the platform console');
  return v;
}
