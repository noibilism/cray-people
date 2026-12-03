'use client';

import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { SESSION_EXPIRED_EVENT, api } from '@/lib/api';
import { can as canFn, canAny as canAnyFn, hasAdminPermission } from '@/lib/auth/permissions';
import { sessionSchema, type SessionData } from '@/lib/schemas';

interface SessionContextValue {
  session: SessionData | null;
  permissions: readonly string[];
  isAdmin: boolean;
  can: (permission: string) => boolean;
  canAny: (permissions: readonly string[]) => boolean;
  refresh: () => Promise<SessionData | null>;
  clear: () => void;
}

const SessionContext = createContext<SessionContextValue | null>(null);

export function SessionProvider({ initial, children }: { initial: SessionData | null; children: ReactNode }) {
  const [session, setSession] = useState<SessionData | null>(initial);

  const refresh = useCallback(async () => {
    try {
      const next = await api.get('/auth/me', { schema: sessionSchema });
      setSession(next);
      return next;
    } catch {
      setSession(null);
      return null;
    }
  }, []);

  useEffect(() => {
    const onExpired = (e: Event) => {
      const realm = (e as CustomEvent<{ realm: string }>).detail?.realm;
      if (realm === 'tenant') {
        setSession(null);
        window.location.assign(
          `/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`,
        );
      }
    };
    window.addEventListener(SESSION_EXPIRED_EVENT, onExpired);
    return () => window.removeEventListener(SESSION_EXPIRED_EVENT, onExpired);
  }, []);

  const value = useMemo<SessionContextValue>(() => {
    const permissions = session?.permissions ?? [];
    return {
      session,
      permissions,
      isAdmin: hasAdminPermission(permissions),
      can: (p) => canFn(permissions, p),
      canAny: (ps) => canAnyFn(permissions, ps),
      refresh,
      clear: () => setSession(null),
    };
  }, [session, refresh]);

  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): SessionContextValue {
  const ctx = useContext(SessionContext);
  if (!ctx) throw new Error('useSession must be used inside <SessionProvider>');
  return ctx;
}

/** Renders children only when the user holds the permission. UI hiding is cosmetic; the API enforces. */
export function Can({
  permission,
  anyOf,
  children,
  fallback = null,
}: {
  permission?: string;
  anyOf?: readonly string[];
  children: ReactNode;
  fallback?: ReactNode;
}) {
  const { can, canAny } = useSession();
  const ok = permission ? can(permission) : anyOf ? canAny(anyOf) : false;
  return <>{ok ? children : fallback}</>;
}
