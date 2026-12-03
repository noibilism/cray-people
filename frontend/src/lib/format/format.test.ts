import { describe, expect, it } from 'vitest';
import {
  formatBytes,
  formatDate,
  formatDateTime,
  formatMoney,
  formatMoneyCompact,
  formatNumber,
  formatPercent,
  formatRelative,
  initials,
  minorDigits,
  slugify,
} from './index';

describe('money', () => {
  it('formats minor units with the currency', () => {
    expect(formatMoney(123456, 'NGN')).toMatch(/1,234\.56/);
    expect(formatMoney(123456, 'NGN')).toContain('NGN'.slice(0, 0) + '₦');
  });
  it('handles zero-decimal currencies', () => {
    expect(minorDigits('JPY')).toBe(0);
    expect(formatMoney(5000, 'JPY')).toMatch(/5,000/);
  });
  it('compact drops empty decimals', () => {
    expect(formatMoney(150000, 'USD', { compact: true, locale: 'en-US' })).toBe('$1,500');
    expect(formatMoney(150050, 'USD', { compact: true, locale: 'en-US' })).toBe('$1,500.50');
  });
  it('supports bigint, null and code display', () => {
    expect(formatMoney(100n, 'USD', { locale: 'en-US' })).toBe('$1.00');
    expect(formatMoney(null, 'USD')).toBe('-');
    expect(formatMoney(100, 'USD', { code: true, locale: 'en-US' })).toContain('USD');
  });
  it('falls back to two digits for an unknown currency', () => {
    expect(minorDigits('???')).toBe(2);
  });
  it('compacts big numbers', () => {
    expect(formatMoneyCompact(1_240_000_000_00, 'USD', 'en-US')).toBe('$1.24B');
  });
});

describe('numbers', () => {
  it('formats numbers, percents and bytes', () => {
    expect(formatNumber(268000, 'en-US')).toBe('268,000');
    expect(formatNumber(undefined)).toBe('-');
    expect(formatNumber(NaN)).toBe('-');
    expect(formatPercent(0.256, 1, 'en-US')).toBe('25.6%');
    expect(formatPercent(null)).toBe('-');
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(50 * 1024 * 1024)).toBe('50 MB');
    expect(formatBytes(-1)).toBe('-');
  });
});

describe('dates', () => {
  it('uses Africa/Lagos by default', () => {
    // 23:30 UTC is 00:30 next day in Lagos (UTC+1)
    expect(formatDate('2026-12-03T23:30:00Z')).toBe('04 Dec 2026');
    expect(formatDate('2026-12-03T23:30:00Z', { tz: 'UTC' })).toBe('03 Dec 2026');
  });
  it('formats date and time and tolerates bad input', () => {
    expect(formatDateTime('2026-12-03T10:05:00Z')).toBe('03 Dec 2026, 11:05');
    expect(formatDate('nonsense')).toBe('-');
    expect(formatDate(null)).toBe('-');
    expect(formatDateTime('')).toBe('-');
    expect(formatRelative(undefined)).toBe('-');
  });
  it('formats relative time', () => {
    const now = new Date('2026-12-03T12:00:00Z');
    expect(formatRelative('2026-12-03T11:00:00Z', now)).toBe('1 hour ago');
    expect(formatRelative('2026-12-05T12:00:00Z', now)).toBe('in 2 days');
    expect(formatRelative('2026-12-03T11:59:50Z', now)).toBe('just now');
  });
});

describe('text helpers', () => {
  it('builds initials', () => {
    expect(initials('Amina Okafor')).toBe('AO');
    expect(initials('  kwame  ')).toBe('K');
    expect(initials('Ada Lovelace King')).toBe('AK');
    expect(initials('')).toBe('?');
    expect(initials(null)).toBe('?');
  });
  it('slugifies', () => {
    expect(slugify('Acme Holdings Ltd.')).toBe('acme-holdings-ltd');
    expect(slugify('Café  Zoë')).toBe('cafe-zoe');
    expect(slugify('x'.repeat(80))).toHaveLength(40);
  });
});
