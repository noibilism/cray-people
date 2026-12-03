export const MIN_PASSWORD = 12;

export interface PasswordCheck {
  ok: boolean;
  problems: string[];
}

/** Client-side mirror of the server policy (the server is authoritative). */
export function checkPassword(pw: string): PasswordCheck {
  const problems: string[] = [];
  if (pw.length < MIN_PASSWORD) problems.push(`At least ${MIN_PASSWORD} characters`);
  if (!/[a-z]/.test(pw) || !/[A-Z]/.test(pw)) problems.push('Upper and lower case letters');
  if (!/\d/.test(pw)) problems.push('A number');
  if (!/[^A-Za-z0-9]/.test(pw)) problems.push('A symbol');
  return { ok: problems.length === 0, problems };
}
