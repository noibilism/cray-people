import { z } from 'zod';
import { pageMetaSchema } from '@/lib/schemas';

const id = z.union([z.string(), z.number()]).transform(String);
const label = z.union([z.string(), z.object({ name: z.string() }).transform((o) => o.name)]);

/** Public directory fields only. Salary, bank, ID and date of birth never appear here. */
export const directoryPersonSchema = z
  .object({
    id,
    name: z.string().nullish(),
    first_name: z.string().nullish(),
    last_name: z.string().nullish(),
    title: z.string().nullish(),
    job_title: z.string().nullish(),
    department: label.nullish(),
    department_path: z.string().nullish(),
    location: label.nullish(),
    entity: label.nullish(),
    email: z.string().nullish(),
    phone: z.string().nullish(),
    avatar_url: z.string().nullish(),
    manager_id: id.nullish(),
    manager_name: z.string().nullish(),
    start_date: z.string().nullish(),
    bio: z.string().nullish(),
  })
  .transform((p) => ({
    id: p.id,
    name: p.name ?? [p.first_name, p.last_name].filter(Boolean).join(' ') ?? 'Unknown',
    title: p.title ?? p.job_title ?? null,
    department: p.department ?? null,
    /** Full path ("Finance / Accounts"); the name when the API sends no path. */
    department_path: p.department_path ?? p.department ?? null,
    location: p.location ?? null,
    entity: p.entity ?? null,
    email: p.email ?? null,
    phone: p.phone ?? null,
    avatar_url: p.avatar_url ?? null,
    manager_id: p.manager_id ?? null,
    manager_name: p.manager_name ?? null,
    start_date: p.start_date ?? null,
    bio: p.bio ?? null,
  }));
export type DirectoryPerson = z.infer<typeof directoryPersonSchema>;

const facetList = z
  .array(
    z.union([
      z.string().transform((s) => ({ value: s, label: s })),
      z
        .object({ id: id.nullish(), value: z.string().nullish(), name: z.string() })
        .transform((o) => ({ value: o.value ?? o.id ?? o.name, label: o.name })),
    ]),
  )
  .default([]);

/** Department facet: the value is the id (what `dept` accepts), the label the full path, sorted by path by the API. */
const departmentFacetList = z
  .array(
    z.union([
      z.string().transform((s) => ({ value: s, label: s, hint: undefined as string | undefined })),
      z
        .object({
          id: id.nullish(),
          name: z.string(),
          code: z.string().nullish(),
          path: z.string().nullish(),
          depth: z.number().nullish(),
          parent_id: id.nullish(),
        })
        .transform((o) => ({ value: o.id ?? o.name, label: o.path || o.name, hint: o.code ?? undefined })),
    ]),
  )
  .default([]);

export const directoryPageSchema = z.object({
  data: z.array(directoryPersonSchema),
  page: pageMetaSchema.default({}),
  facets: z.object({ entities: facetList, departments: departmentFacetList, locations: facetList }).partial().nullish(),
});
export type DirectoryFacetOption = { value: string; label: string; hint?: string | undefined };

export interface OrgNode {
  id: string;
  name: string;
  title: string | null;
  avatar_url: string | null;
  manager_id: string | null;
  reports_count: number | null;
  reports: OrgNode[];
}

const rawOrgNode: z.ZodType<RawOrg> = z.lazy(() =>
  z.object({
    id,
    name: z.string().nullish(),
    title: z.string().nullish(),
    avatar_url: z.string().nullish(),
    manager_id: id.nullish(),
    reports_count: z.number().nullish(),
    reports: z.array(rawOrgNode).nullish(),
  }),
) as z.ZodType<RawOrg>;
interface RawOrg {
  id: string;
  name?: string | null;
  title?: string | null;
  avatar_url?: string | null;
  manager_id?: string | null;
  reports_count?: number | null;
  reports?: RawOrg[] | null;
}

function normalise(n: RawOrg): OrgNode {
  const reports = (n.reports ?? []).map(normalise);
  return {
    id: n.id,
    name: n.name ?? 'Unknown',
    title: n.title ?? null,
    avatar_url: n.avatar_url ?? null,
    manager_id: n.manager_id ?? null,
    reports_count: n.reports_count ?? (reports.length || null),
    reports,
  };
}

/** Builds roots from nested nodes or a flat list with manager_id. */
export function buildOrgTree(input: RawOrg[]): OrgNode[] {
  const nodes = input.map(normalise);
  if (nodes.some((n) => n.reports.length > 0) || nodes.length === 1) return nodes;
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const roots: OrgNode[] = [];
  for (const n of nodes) {
    const parent = n.manager_id ? byId.get(n.manager_id) : undefined;
    if (parent && parent !== n) parent.reports.push(n);
    else roots.push(n);
  }
  for (const n of nodes) if (n.reports.length) n.reports_count = n.reports.length;
  return roots;
}

/** {data:[flat or nested]}, {data:{node}}, {root:{node}} or a bare node. */
export const orgChartSchema = z.union([
  z.object({ data: z.array(rawOrgNode) }).transform((r) => buildOrgTree(r.data)),
  z.object({ data: rawOrgNode }).transform((r) => buildOrgTree([r.data])),
  z.object({ root: rawOrgNode }).transform((r) => buildOrgTree([r.root])),
  rawOrgNode.transform((n) => buildOrgTree([n])),
]);
