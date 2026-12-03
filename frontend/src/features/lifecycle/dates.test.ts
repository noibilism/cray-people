import { describe, expect, it } from 'vitest';
import { daysUntil, joinerSchedule, startLabel } from './dates';

const now = new Date('2026-12-03T10:00:00Z');

describe('lifecycle dates', () => {
  it('computes days until a start date', () => {
    expect(daysUntil('2026-12-08', now)).toBe(5);
    expect(daysUntil('2026-12-03', now)).toBe(0);
    expect(daysUntil('2026-12-01', now)).toBe(-2);
    expect(daysUntil('', now)).toBeNull();
    expect(daysUntil('nonsense', now)).toBeNull();
  });
  it('labels start dates', () => {
    expect(startLabel('2026-12-03', now)).toBe('Starts today');
    expect(startLabel('2026-12-04', now)).toBe('Starts tomorrow');
    expect(startLabel('2026-12-10', now)).toBe('Starts in 7 days');
    expect(startLabel('2026-12-02', now)).toBe('Started 1 day ago');
    expect(startLabel('2026-11-30', now)).toBe('Started 3 days ago');
    expect(startLabel(null, now)).toBe('No start date');
  });
  it('creates accounts 3 days before start and activates at 08:00 on the day', () => {
    expect(joinerSchedule('2027-01-04')).toEqual({
      createOn: '2027-01-01',
      activateOn: '2027-01-04',
      activateAt: '08:00',
    });
    expect(joinerSchedule(undefined)).toBeNull();
  });
});
