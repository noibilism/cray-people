import { describe, expect, it } from 'vitest';
import { firstName, greeting, internalHref, longDate, safeUrl } from './shared';

describe('shared helpers', () => {
  it('only follows same-site paths', () => {
    expect(internalHref('/policies?doc=1')).toBe('/policies?doc=1');
    expect(internalHref('//evil.test')).toBeNull();
    expect(internalHref('https://evil.test')).toBeNull();
    expect(internalHref('javascript:alert(1)')).toBeNull();
    expect(internalHref('/a\\b')).toBeNull();
    expect(internalHref(null)).toBeNull();
  });
  it('allows https and internal URLs for downloads only', () => {
    expect(safeUrl('https://files.test/a.pdf')).toBe('https://files.test/a.pdf');
    expect(safeUrl('/api/v1/x')).toBe('/api/v1/x');
    expect(safeUrl('http://files.test/a.pdf')).toBeNull();
    expect(safeUrl('data:text/html,hi')).toBeNull();
    expect(safeUrl('not a url')).toBeNull();
    expect(safeUrl(undefined)).toBeNull();
  });
  it('greets by Lagos time of day', () => {
    expect(greeting(new Date('2026-12-03T07:00:00Z'))).toBe('Good morning');
    expect(greeting(new Date('2026-12-03T12:00:00Z'))).toBe('Good afternoon');
    expect(greeting(new Date('2026-12-03T20:00:00Z'))).toBe('Good evening');
  });
  it('formats the date and first name', () => {
    expect(longDate(new Date('2026-12-03T12:00:00Z'))).toContain('Thursday');
    expect(firstName('Kwame Kofi Mensah')).toBe('Kwame');
    expect(firstName('')).toBe('there');
    expect(firstName(null)).toBe('there');
  });
});
