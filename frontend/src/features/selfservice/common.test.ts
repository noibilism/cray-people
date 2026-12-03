import { describe, expect, it, vi } from 'vitest';
import { z } from 'zod';
import {
  downloadBlob,
  fileTypeOk,
  listOf,
  newKey,
  safeFileName,
  toMinor,
  todayLagos,
  workingDays,
  ymd,
  parseYmd,
} from './common';

describe('toMinor', () => {
  it('converts major units without float drift', () => {
    expect(toMinor('12500', 'NGN')).toBe(1_250_000);
    expect(toMinor('0.1', 'NGN')).toBe(10);
    expect(toMinor('1,234.56', 'USD')).toBe(123_456);
    expect(toMinor('500', 'JPY')).toBe(500);
  });
  it('rejects bad input and excess precision', () => {
    expect(toMinor('abc', 'NGN')).toBeNull();
    expect(toMinor('-5', 'NGN')).toBeNull();
    expect(toMinor('1.005', 'USD')).toBeNull();
    expect(toMinor('', 'USD')).toBeNull();
  });
});

describe('workingDays', () => {
  it('counts Mon-Fri and skips holidays', () => {
    expect(workingDays('2026-12-14', '2026-12-18')).toBe(5);
    expect(workingDays('2026-12-14', '2026-12-20')).toBe(5);
    expect(workingDays('2026-12-24', '2026-12-28', new Set(['2026-12-25']))).toBe(2);
    expect(workingDays('2026-12-18', '2026-12-14')).toBe(0);
  });
});

describe('helpers', () => {
  it('parses a bare array or a page', () => {
    const s = listOf(z.object({ id: z.string() }));
    expect(s.parse([{ id: 'a' }])).toEqual([{ id: 'a' }]);
    expect(s.parse({ data: [{ id: 'b' }], page: {} })).toEqual([{ id: 'b' }]);
  });
  it('makes keys, names and dates', () => {
    expect(newKey()).not.toEqual(newKey());
    expect(safeFileName('Payslip 2026-11 / Net!', 'pdf')).toBe('payslip-2026-11-net.pdf');
    expect(ymd(parseYmd('2026-03-09'))).toBe('2026-03-09');
    expect(todayLagos(new Date('2026-06-01T23:30:00Z'))).toBe('2026-06-02');
  });
  it('checks file type and extension together', () => {
    const f = (name: string, type: string) => new File(['x'], name, { type });
    expect(fileTypeOk(f('a.pdf', 'application/pdf'), ['application/pdf'], ['.pdf'])).toBe(true);
    expect(fileTypeOk(f('a.exe', 'application/pdf'), ['application/pdf'], ['.pdf'])).toBe(false);
    expect(fileTypeOk(f('a.pdf', 'text/html'), ['application/pdf'], ['.pdf'])).toBe(false);
  });
  it('downloads through a temporary link', () => {
    URL.createObjectURL = vi.fn(() => 'blob:x');
    URL.revokeObjectURL = vi.fn();
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    downloadBlob(new Blob(['x']), 'a.pdf');
    expect(click).toHaveBeenCalled();
    click.mockRestore();
  });
});
