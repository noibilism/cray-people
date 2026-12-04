import { z } from 'zod';

const kpi = z
  .object({
    value: z.number(),
    delta: z.number().nullish(),
    sub: z.string().nullish(),
    spark: z.array(z.number()).nullish(),
  })
  .passthrough();

const series = z.object({ name: z.string(), values: z.array(z.number()) });

/**
 * Contract v1 lists the dashboard sections but not field names; this is the shape the
 * frontend codes to (recorded in docs/FRONTEND-PAGES-DONE.md). Every block is optional so a
 * partial response still renders, with an empty state per card.
 */
export const dashboardSchema = z
  .object({
    updated_at: z.string().nullish(),
    currency: z.string().length(3).default('NGN'),
    entity_count: z.number().nullish(),
    entities: z.array(z.object({ id: z.string(), name: z.string() })).nullish(),
    kpis: z
      .object({
        headcount: kpi.nullish(),
        payroll_cost: kpi.nullish(),
        attrition: kpi.nullish(),
        open_vacancies: kpi.nullish(),
        time_to_hire: kpi.nullish(),
        compliance: kpi.nullish(),
      })
      .default({}),
    headcount: z
      .object({
        labels: z.array(z.string()),
        values: z.array(z.number()),
        hires: z.array(z.number()).default([]),
        exits: z.array(z.number()).default([]),
      })
      .nullish(),
    headcount_by_entity: z.array(z.object({ name: z.string(), value: z.number() })).default([]),
    payroll_by_entity: z.object({ labels: z.array(z.string()), series: z.array(series) }).nullish(),
    attrition_by_department: z
      .object({
        target: z.number().nullish(),
        rows: z.array(z.object({ name: z.string(), value: z.number() })),
      })
      .nullish(),
    funnel: z.array(z.object({ name: z.string(), value: z.number() })).default([]),
    approvals: z
      .object({
        total: z.number().default(0),
        breached: z.number().default(0),
        items: z
          .array(
            z.object({
              id: z.string(),
              type: z.string(),
              employee: z.string(),
              department: z.string().nullish(),
              department_path: z.string().nullish(),
              entity: z.string().nullish(),
              waiting: z.string().nullish(),
              breached: z.boolean().nullish(),
              href: z.string().nullish(),
            }),
          )
          .default([]),
      })
      .nullish(),
    payroll_run: z
      .object({
        title: z.string(),
        subtitle: z.string().nullish(),
        current: z.number().default(0),
        steps: z.array(z.object({ label: z.string(), date: z.string().nullish() })),
        href: z.string().nullish(),
      })
      .nullish(),
    compliance: z
      .object({ rows: z.array(z.string()), cols: z.array(z.string()), values: z.array(z.array(z.number())) })
      .nullish(),
    attention: z
      .array(
        z.object({
          key: z.string(),
          label: z.string(),
          detail: z.string().nullish(),
          count: z.number(),
          href: z.string().nullish(),
        }),
      )
      .default([]),
    provisioning: z
      .array(
        z.object({
          provider: z.string(),
          name: z.string(),
          status: z.string(),
          detail: z.string().nullish(),
        }),
      )
      .default([]),
    upcoming: z
      .array(
        z.object({
          date: z.string(),
          title: z.string(),
          detail: z.string().nullish(),
          count: z.number().nullish(),
          kind: z.string().nullish(),
        }),
      )
      .default([]),
  })
  .passthrough();
export type Dashboard = z.infer<typeof dashboardSchema>;

export const entityRefSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    code: z.string().nullish(),
    currency: z.string().nullish(),
    country: z.string().nullish(),
  })
  .passthrough();
export type EntityRef = z.infer<typeof entityRefSchema>;
