import { describe, expect, it } from 'vitest';
import { importErrorText } from './ImportDialog';

describe('importErrorText for bio columns', () => {
  it('names the row, the column and the allowed values', () => {
    expect(importErrorText({ row: 4, field: 'gender', message: 'is not one of: male, female, other, prefer_not_to_say' })).toBe(
      'Row 4: gender is not one of: male, female, other, prefer_not_to_say',
    );
    expect(importErrorText({ row: 7, field: 'nationality', message: 'must be a two letter country code' })).toBe(
      'Row 7: nationality must be a two letter country code',
    );
  });
});
