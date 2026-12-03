'use client';

import { useSession } from '@/lib/auth/context';

/** Shown in the tenant portals while the signed-in session is a platform support (impersonation) session. */
export function SupportSessionBanner() {
  const { session } = useSession();
  if (!session?.session?.impersonating) return null;
  const end = async () => {
    await fetch('/session/impersonate', { method: 'DELETE' }).catch(() => undefined);
    window.location.assign('/platform/tenants');
  };
  return (
    <div
      role="status"
      data-testid="support-session-banner"
      className="flex flex-wrap items-center gap-3 bg-coral px-4 py-2 text-sm font-semibold text-navy lg:px-8"
    >
      <span className="font-extrabold">Read-only support session</span>
      <span>You are viewing {session.tenant.name} as platform support. Nothing you do here can change data.</span>
      <button
        type="button"
        onClick={end}
        data-testid="btn-end-support-session"
        className="ml-auto h-8 rounded-ctl border border-navy/40 px-3 text-[13px] font-bold hover:bg-white/30"
      >
        End session
      </button>
    </div>
  );
}
