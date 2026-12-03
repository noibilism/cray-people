/** Permission strings are `module:action`, e.g. `payroll:read`. `*` and `module:*` are wildcards. */
export type PermissionList = readonly string[];

export function can(permissions: PermissionList | null | undefined, needed: string): boolean {
  if (!permissions || permissions.length === 0) return false;
  if (permissions.includes('*') || permissions.includes(needed)) return true;
  const [module] = needed.split(':');
  return permissions.includes(`${module}:*`);
}

export function canAny(permissions: PermissionList | null | undefined, needed: readonly string[]): boolean {
  return needed.some((p) => can(permissions, p));
}

export function canAll(permissions: PermissionList | null | undefined, needed: readonly string[]): boolean {
  return needed.every((p) => can(permissions, p));
}

/** Prefixes that denote employee self-service rather than admin capability. */
const SELF_PREFIXES = ['self:', 'me:', 'employee:', 'team:'];

/** Holding at least one non-self permission makes a user an admin-console user. The API still checks each route. */
export function hasAdminPermission(permissions: PermissionList | null | undefined): boolean {
  if (!permissions) return false;
  return permissions.some((p) => !SELF_PREFIXES.some((s) => p.startsWith(s)));
}
