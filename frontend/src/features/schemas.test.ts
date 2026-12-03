import { describe, expect, it } from 'vitest';
import { buildOrgTree, directoryPersonSchema, orgChartSchema } from './directory/schemas';
import { feedItemSchema, newsDetailSchema, searchResponseSchema, widgetsSchema } from './intranet/schemas';
import { onboardingSchema } from './onboarding/schemas';
import { policyDetailSchema, policySchema } from './policies/schemas';
import {
  bankChangeSchema,
  bankSchema,
  changeRequestSchema,
  maskAccount,
  profileChangeSchema,
  profileSchema,
} from './profile/schemas';

describe('intranet schemas', () => {
  it('normalises feed items with defaults and author fallbacks', () => {
    const item = feedItemSchema.parse({
      id: 5,
      body: 'Hi',
      author_name: 'Esi',
      author_title: 'Lead',
      created_at: '2026-12-01',
    });
    expect(item.id).toBe('5');
    expect(item.author).toMatchObject({ name: 'Esi', title: 'Lead' });
    expect(item.at).toBe('2026-12-01');
    expect(item.reaction_count).toBe(0);
    expect(item.comments).toEqual([]);
  });
  it('normalises comments and news details', () => {
    const n = newsDetailSchema.parse({
      id: 'n1',
      title: 'T',
      author_name: 'Olu',
      comments: [
        { id: 1, body: 'b', author: { name: 'Esi' } },
        { id: 2, body: 'c' },
      ],
    });
    expect(n.author?.name).toBe('Olu');
    expect(n.comments.map((c) => c.author_name)).toEqual(['Esi', 'Colleague']);
  });
  it('parses search results in all three response shapes', () => {
    const grouped = { people: [{ id: 1, name: 'Amina' }], policies: [], courses: [], news: [] };
    expect(searchResponseSchema.parse({ data: grouped }).people[0]?.title).toBe('Amina');
    expect(searchResponseSchema.parse(grouped).people).toHaveLength(1);
    const flat = searchResponseSchema.parse({
      data: [
        { id: 'a', type: 'person', name: 'Amina' },
        { id: 'p', type: 'policy', title: 'AML' },
        { id: 'c', type: 'courses', title: 'Course' },
        { id: 'n', type: 'article', title: 'News' },
        { id: 'x', type: 'other', title: 'Ignored' },
      ],
    });
    expect([flat.people.length, flat.policies.length, flat.courses.length, flat.news.length]).toEqual([
      1, 1, 1, 1,
    ]);
  });
  it('widgets default to empty lists', () => {
    expect(widgetsSchema.parse({}).celebrations).toEqual([]);
  });
});

describe('directory schemas', () => {
  it('keeps public fields and builds a name', () => {
    const p = directoryPersonSchema.parse({
      id: 1,
      first_name: 'Amina',
      last_name: 'Okafor',
      job_title: 'HR',
      department: { name: 'People' },
      salary: 1,
    });
    expect(p).toMatchObject({ id: '1', name: 'Amina Okafor', title: 'HR', department: 'People' });
    expect('salary' in p).toBe(false);
  });
  it('builds a tree from a flat list and from nested nodes', () => {
    const flat = buildOrgTree([
      { id: 'a', name: 'A' },
      { id: 'b', name: 'B', manager_id: 'a' },
      { id: 'c', name: 'C', manager_id: 'a' },
    ]);
    expect(flat).toHaveLength(1);
    expect(flat[0]?.reports.map((r) => r.id)).toEqual(['b', 'c']);
    expect(flat[0]?.reports_count).toBe(2);
    const nested = orgChartSchema.parse({ data: { id: 'a', name: 'A', reports: [{ id: 'b', name: 'B' }] } });
    expect(nested[0]?.reports[0]?.id).toBe('b');
    expect(orgChartSchema.parse({ root: { id: 'z' } })[0]?.name).toBe('Unknown');
    expect(orgChartSchema.parse({ id: 'q', name: 'Q' })).toHaveLength(1);
    expect(
      orgChartSchema.parse({
        data: [
          { id: 'a', name: 'A' },
          { id: 'b', name: 'B', manager_id: 'a' },
        ],
      }),
    ).toHaveLength(1);
  });
});

describe('policy schemas', () => {
  it('derives the acknowledgement state', () => {
    const base = { id: 1, title: 'P' };
    expect(policySchema.parse({ ...base, requires_acknowledgement: true }).state).toBe('pending');
    expect(
      policySchema.parse({ ...base, requires_acknowledgement: true, acknowledged_at: '2026-01-01' }).state,
    ).toBe('acknowledged');
    expect(policySchema.parse({ ...base, status: 'acknowledged' }).state).toBe('acknowledged');
    expect(policySchema.parse(base).state).toBe('none');
    expect(
      policyDetailSchema.parse({ ...base, version: 3, versions: [{ version: 2 }] }).versions[0]?.version,
    ).toBe('2');
  });
});

describe('profile schemas', () => {
  it('masks account numbers to the last four digits', () => {
    expect(maskAccount('0123456789')).toBe('****6789');
    expect(maskAccount('****4821')).toBe('****4821');
    expect(maskAccount('12')).toBe('****');
    expect(maskAccount(null)).toBeNull();
    expect(bankSchema.parse({ account_number: '0123456789' })?.masked).toBe('****6789');
    expect(bankSchema.parse(null)).toBeNull();
  });
  it('normalises the profile and change requests', () => {
    expect(profileSchema.parse({ first_name: 'A', last_name: 'B', job_title: 'Eng' })).toMatchObject({
      name: 'A B',
      title: 'Eng',
    });
    const c = changeRequestSchema.parse({
      id: 1,
      field: 'emergency_contact_name',
      value: 'X',
      status: 'PENDING',
    });
    expect(c).toMatchObject({ label: 'Emergency contact', new_value: 'X', status: 'pending' });
  });
  it('validates form input', () => {
    expect(
      profileChangeSchema.safeParse({
        phone: 'abc',
        address: '',
        emergency_contact_name: '',
        emergency_contact_phone: '',
      }).success,
    ).toBe(false);
    expect(
      profileChangeSchema.safeParse({
        phone: '+234 801 000 0000',
        address: '',
        emergency_contact_name: '',
        emergency_contact_phone: '',
      }).success,
    ).toBe(true);
    expect(
      bankChangeSchema.safeParse({ bank_name: 'A', account_name: 'Bb', account_number: '12' }).success,
    ).toBe(false);
    expect(
      bankChangeSchema.safeParse({ bank_name: 'Access', account_name: 'Tunde', account_number: '0123456789' })
        .success,
    ).toBe(true);
  });
});

describe('onboarding schema', () => {
  it('accepts array, data and tasks shapes and derives completion', () => {
    const t = { id: 1, name: 'Do it', status: 'done' };
    expect(onboardingSchema.parse([t]).tasks[0]).toMatchObject({ title: 'Do it', complete: true });
    expect(onboardingSchema.parse({ data: [{ id: 2, title: 'x' }] }).tasks[0]?.complete).toBe(false);
    expect(
      onboardingSchema.parse({ tasks: [{ id: 3, title: 'x', completed_at: '2026-01-01' }] }).tasks[0]
        ?.complete,
    ).toBe(true);
    expect(
      onboardingSchema.parse({
        data: { tasks: [{ id: 4, title: 'x', completed: true }], start_date: '2026-01-01' },
      }).start_date,
    ).toBe('2026-01-01');
  });
});
