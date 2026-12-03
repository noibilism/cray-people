/**
 * Short-lived MFA challenge held in memory only (never localStorage/sessionStorage).
 * It survives client-side navigation from /login to /mfa and is lost on reload, which sends the user back to login.
 */
export interface MfaChallenge {
  token: string;
  realm: 'tenant' | 'platform';
  enrollRequired: boolean;
  next: string;
  createdAt: number;
}

let current: MfaChallenge | null = null;
const TTL_MS = 5 * 60_000;

export function setMfaChallenge(c: Omit<MfaChallenge, 'createdAt'>) {
  current = { ...c, createdAt: Date.now() };
}
export function getMfaChallenge(now = Date.now()): MfaChallenge | null {
  if (current && now - current.createdAt > TTL_MS) current = null;
  return current;
}
export function clearMfaChallenge() {
  current = null;
}
