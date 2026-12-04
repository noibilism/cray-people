'use client';

import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';
import { api } from '@/lib/api';
import { listOf } from './http';

const refSchema = z.object({
  id: z.string(),
  name: z.string().nullish(),
  title: z.string().nullish(),
  code: z.string().nullish(),
});
export interface Ref {
  id: string;
  name: string;
}

function norm(r: z.infer<typeof refSchema>): Ref {
  return { id: r.id, name: r.name ?? r.title ?? r.code ?? r.id };
}

function useRefs(path: string) {
  return useQuery({
    queryKey: ['lookup', path],
    staleTime: 5 * 60_000,
    queryFn: async () =>
      (await api.get(path, { query: { limit: 100 }, schema: listOf(refSchema) })).data.map(norm),
  });
}
export const useDepartments = () => useRefs('/admin/departments');
export const useEntities = () => useRefs('/admin/entities');
export const useRoles = () => useRefs('/admin/roles');

const personSchema = z.object({
  id: z.string(),
  name: z.string().nullish(),
  full_name: z.string().nullish(),
  first_name: z.string().nullish(),
  last_name: z.string().nullish(),
  email: z.string().nullish(),
  department: z.string().nullish(),
  department_name: z.string().nullish(),
  department_path: z.string().nullish(),
});
export interface PersonRef {
  id: string;
  name: string;
  email?: string | undefined;
  department?: string | undefined;
}
function normPerson(p: z.infer<typeof personSchema>): PersonRef {
  const name =
    p.name ?? p.full_name ?? ([p.first_name, p.last_name].filter(Boolean).join(' ') || p.email || p.id);
  return {
    id: p.id,
    name,
    email: p.email ?? undefined,
    department: p.department_path ?? p.department_name ?? p.department ?? undefined,
  };
}

export async function searchPeople(q: string): Promise<PersonRef[]> {
  const res = await api.get('/directory', { query: { q, limit: 8 }, schema: listOf(personSchema) });
  return res.data.map(normPerson);
}

/** Resolve typed text to exactly one person, or tell the caller why not. */
export async function resolvePerson(
  text: string,
  picked: PersonRef | null,
): Promise<{ person: PersonRef } | { error: string }> {
  if (picked && picked.name === text) return { person: picked };
  const t = text.trim();
  if (!t) return { error: 'Choose a person' };
  const found = await searchPeople(t);
  if (found.length === 1 && found[0]) return { person: found[0] };
  if (found.length === 0) return { error: 'No one matches that name' };
  const exact = found.filter((p) => p.name.toLowerCase() === t.toLowerCase());
  if (exact.length === 1 && exact[0]) return { person: exact[0] };
  return { error: 'More than one person matches. Pick one from the list.' };
}
