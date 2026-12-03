import { describe, expect, it } from 'vitest';
import { trustedClientIp } from './clientIp';

describe('trustedClientIp', () => {
  it('ignores a browser supplied prefix and takes the entry the edge appended', () => {
    expect(trustedClientIp('6.6.6.6, 198.51.100.7', 1)).toBe('198.51.100.7');
    expect(trustedClientIp('6.6.6.6, 198.51.100.7, 10.0.0.1', 2)).toBe('198.51.100.7');
  });
  it('drops values that are not addresses and short chains', () => {
    expect(trustedClientIp('<script>', 1)).toBeNull();
    expect(trustedClientIp('1.2.3.4', 2)).toBeNull();
    expect(trustedClientIp(null, 1)).toBeNull();
  });
  it('accepts IPv6', () => {
    expect(trustedClientIp('2001:db8::1', 1)).toBe('2001:db8::1');
  });
});
