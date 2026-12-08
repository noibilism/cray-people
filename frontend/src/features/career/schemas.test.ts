import { describe, expect, it } from 'vitest';
import { careerPersonSchema, careerSchema, planSchema, readinessSchema, teamMemberSchema } from './schemas';

describe('career schemas', () => {
  it('reads an unmapped person from null family and level, with no ladder', () => {
    const c = careerSchema.parse({ family: null, level: null, grade: null, next_level: null, competencies_current: [], competencies_next: [], plan: null });
    expect(c.mapped).toBe(false);
    expect(c.ladder).toEqual([]);
  });

  it('reads objects for family, grade, level and next level with their one line notes', () => {
    const c = careerSchema.parse({
      employee: { id: 'e1', name: 'Ife' },
      family: { id: 'f', name: 'Engineering', code: 'ENG' },
      grade: { id: 'g', name: 'G3', code: 'G3' },
      level: { id: 'l1', title: 'Engineer II', rank: 2, note: 'a' },
      next_level: { id: 'l2', title: 'Senior Engineer', rank: 3, note: 'Leads a small project' },
    });
    expect(c).toMatchObject({ mapped: true, name: 'Ife', family: 'Engineering', grade: 'G3', level: 'Engineer II', nextLevel: 'Senior Engineer', levelNoteNext: 'Leads a small project' });
  });

  it('uses the API goal limit and author names', () => {
    const p = planSchema.parse({
      id: 'p',
      status: 'active',
      goal_limit: 4,
      can_add_goal: false,
      goals: [{ id: 'g', title: 'T', proposed_by: 'manager', comments: [{ id: 'c', author_name: 'Sam', body: 'Hi', created_at: '2026-12-01T00:00:00Z' }] }],
    });
    expect(p.canAddGoal).toBe(false);
    expect(p.goals[0]).toMatchObject({ agreed: true, proposedBy: 'manager' });
    expect(p.goals[0]?.comments[0]).toMatchObject({ author: 'Sam', at: '2026-12-01T00:00:00Z' });
  });

  it('maps readiness states, falling back to not enough data', () => {
    expect(readinessSchema.parse({ state: 'ready_to_discuss', reasons: ['x'] }).state).toBe('ready_to_discuss');
    expect(readinessSchema.parse({ state: 'Ready to discuss' }).state).toBe('ready_to_discuss');
    expect(readinessSchema.parse({ state: 'odd' }).state).toBe('not_enough_data');
  });

  it('reads nested goal counts on a team row and objects on an admin people row', () => {
    const t = teamMemberSchema.parse({ employee_id: 'e', name: 'A', level: { id: 'l', title: 'Engineer I', rank: 1 }, goals: { total: 3, agreed: 2, done: 1 }, readiness: { state: 'building', reasons: [] } });
    expect(t).toMatchObject({ goalsTotal: 3, goalsDone: 1, level: 'Engineer I' });
    const p = careerPersonSchema.parse({ employee_id: 'e', name: 'A', entity_name: 'Cray', grade: { id: 'g', name: 'G3' }, family: null, level: null, grade_differs: false });
    expect(p).toMatchObject({ entity: 'Cray', grade: 'G3', family: null, level: null });
  });
});
