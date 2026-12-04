import { Locator, Page, expect } from '@playwright/test';

type Scope = Page | Locator;

/**
 * Choose an option in a searchable dropdown (role=combobox) like a person does: open it, type to filter, click the best match.
 * `{ index: n }` clicks the n-th real choice instead (0 = first, skipping an empty choice such as "All entities").
 * Dropdowns inside a dialog are fixed-position next to the input, so the listbox is found on the page.
 */
export async function pick(combo: Locator, choice: string | { index: number }): Promise<void> {
  const page = combo.page();
  await combo.click();
  const list = page.getByRole('listbox');
  await expect(list).toBeVisible();
  const real = list.locator('[role="option"]:not([data-value=""])');
  if (typeof choice === 'string') {
    await combo.fill(choice);
    await expect(real.first()).toBeVisible();
    await real.first().click();
  } else {
    await expect(real.nth(choice.index)).toBeVisible();
    await real.nth(choice.index).click();
  }
  await expect(list).toBeHidden();
}

/** The value a searchable dropdown holds (id or ISO code). */
export async function pickedValue(combo: Locator): Promise<string> {
  return (await combo.getAttribute('data-value')) ?? '';
}

/** Fill `field-<name>` inputs. Handles input/textarea, native select (by value or label), searchable dropdowns (role=combobox) and checkbox booleans. */
export async function fillForm(scope: Scope, values: Record<string, string | number | boolean>): Promise<void> {
  for (const [name, v] of Object.entries(values)) {
    const el = scope.getByTestId(`field-${name}`);
    await expect(el, `field-${name} should be visible`).toBeVisible();
    const tag = await el.evaluate((n) => (n as HTMLElement).tagName.toLowerCase());
    // Only the shared SearchableSelect (it always has data-value); type-ahead text inputs such as the person picker are plain fills.
    const isCombo = (await el.getAttribute('role')) === 'combobox' && (await el.getAttribute('data-value')) !== null;
    if (isCombo) {
      await pick(el, String(v));
    } else if (typeof v === 'boolean') {
      await el.setChecked(v);
    } else if (tag === 'select') {
      await el.selectOption(String(v));
    } else {
      await el.fill(String(v));
    }
  }
}

export const click = (scope: Scope, id: string) => scope.getByTestId(`btn-${id}`).click();

/** Expect a toast of the given kind (data-kind attribute) to be visible. */
export async function expectToast(page: Page, kind: 'success' | 'error' = 'success', text?: string | RegExp): Promise<void> {
  const t = page.locator(`[data-testid="toast"][data-kind="${kind}"]`).first();
  await expect(t).toBeVisible();
  if (text) await expect(t).toContainText(text);
}

/** Pick an ISO date n days from today (UTC-agnostic enough for UI date inputs). */
export function isoDay(offsetDays: number): string {
  const d = new Date();
  d.setUTCDate(d.getUTCDate() + offsetDays);
  return d.toISOString().slice(0, 10);
}

/** Next Monday + offset, skipping weekends, so leave requests never land on a weekend. */
export function workday(offset = 14): string {
  const d = new Date();
  d.setUTCDate(d.getUTCDate() + offset);
  while ([0, 6].includes(d.getUTCDay())) d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
}

export const tiny = {
  pdf: { name: 'receipt.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF') },
  png: {
    name: 'receipt.png',
    mimeType: 'image/png',
    buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64'),
  },
  csv: { name: 'people.csv', mimeType: 'text/csv', buffer: Buffer.from('first_name,last_name,email\nQa,Import,qa.import@cray.test\n') },
};

/** Collect console errors and 5xx API responses so a page test can assert a clean load. */
export function watchHealth(page: Page) {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(`pageerror: ${e.message}`));
  page.on('console', (m) => {
    if (m.type() === 'error' && !/favicon|Failed to load resource.*(401|403|404)/.test(m.text())) errors.push(`console: ${m.text()}`);
  });
  page.on('response', (r) => {
    if (r.status() >= 500) errors.push(`HTTP ${r.status()} ${r.request().method()} ${r.url()}`);
  });
  return { errors, expectClean: () => expect(errors, errors.join('\n')).toEqual([]) };
}
