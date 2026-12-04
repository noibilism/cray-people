import { test, expect } from '../support/fixtures';
import type { Api } from '../support/api';
import { Dialog, open } from '../support/pages';
import { expectToast, fillForm, isoDay } from '../support/helpers';
import { uniq } from '../support/env';

/** Employee Overview bio panels: health information and dependants. */

async function hire(api: Api): Promise<{ id: string; first: string; last: string }> {
  const last = uniq('Bio').replace(/[^a-zA-Z]/g, '') || 'Bioer';
  const first = 'Bimi';
  const ents = await api.list<{ id: string }>('/admin/entities', { limit: 5 });
  const p = await api.create<{ id: string }>('/admin/people', {
    first_name: first,
    last_name: last,
    email: `${last.toLowerCase()}@cray.test`,
    job_title: 'Tester',
    start_date: isoDay(-30),
    entity_id: ents[0]!.id,
  });
  return { id: p.id, first, last };
}

test.describe('employee Overview: bio panels', () => {
  test('edit health information and see it on the panel @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await open(page, `/admin/people/${p.id}`);
    const panel = page.getByTestId('panel-overview');
    await expect(panel).toBeVisible();
    await expect(panel).toContainText('Health');

    await panel.getByTestId('btn-edit-health').click();
    const d = new Dialog(page, 'health');
    await d.expectOpen();
    await fillForm(d.root, { blood_group: 'O+', genotype: 'AS' });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await d.expectClosed();
    const health = panel.locator('section, div').filter({ has: page.getByTestId('btn-edit-health') }).first();
    await expect(health).toContainText('O+');
    await expect(health).toContainText('AS');

    // change it again, then clear a value
    await panel.getByTestId('btn-edit-health').click();
    await fillForm(d.root, { blood_group: 'B-', genotype: '' });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await expect(health).toContainText('B-');
    await expect(health).not.toContainText('O+');

    // it persisted: a reload shows the same value
    await page.reload();
    await expect(page.getByTestId('panel-overview')).toContainText('B-');
  });

  test('add a dependant, see it listed, then remove it @admin', async ({ as }) => {
    const { page, api } = await as('amina');
    const p = await hire(api);
    await open(page, `/admin/people/${p.id}`);
    const panel = page.getByTestId('panel-overview');
    await expect(panel.getByTestId('row-dependant')).toHaveCount(0);

    await panel.getByTestId('btn-add-dependant').click();
    const d = new Dialog(page, 'dependant');
    await d.btn('submit').click();
    await expect(d.root.getByTestId('error-full_name')).toBeVisible();
    const name = `Dara ${p.last}`;
    await fillForm(d.root, { full_name: name, relationship: 'child', gender: 'female', date_of_birth: '2019-05-17' });
    await d.btn('submit').click();
    await expectToast(page, 'success');
    await d.expectClosed();

    const row = panel.getByTestId('row-dependant').filter({ hasText: name });
    await expect(row).toHaveCount(1);
    await expect(row).toContainText(/child/i);

    // a second one, then remove the first: only the right one goes
    await panel.getByTestId('btn-add-dependant').click();
    const other = `Femi ${p.last}`;
    await fillForm(d.root, { full_name: other, relationship: 'spouse' });
    await d.btn('submit').click();
    await expect(panel.getByTestId('row-dependant')).toHaveCount(2);

    await row.getByTestId('btn-remove-dependant').click();
    await expectToast(page, 'success', /Dependant removed/);
    await expect(panel.getByTestId('row-dependant')).toHaveCount(1);
    await expect(panel.getByTestId('row-dependant')).toContainText(other);
    await expect(panel).not.toContainText(name);
  });
});
