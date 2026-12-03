import { test, expect } from '../support/fixtures';
import { DataList, Dialog, open } from '../support/pages';
import { expectToast, fillForm } from '../support/helpers';
import { uniq } from '../support/env';

test.describe('employee story: benefits enrolment', () => {
  test('enrol in an HMO plan with a dependant and see the premium @smoke', async ({ as }) => {
    const dep = uniq('dep');
    const { page } = await as('tunde');
    await open(page, '/benefits');
    await expect(page.getByTestId('benefit-plan').first()).toBeVisible();
    await page.getByTestId('btn-add-dependant').click();
    const dd = new Dialog(page, 'dependant');
    await fillForm(dd.root, { name: dep, relationship: 'child', dob: '2018-05-01' });
    await dd.btn('submit').click();
    await expectToast(page, 'success');
    await expect(new DataList(page, 'dependants').rowWith(dep)).toBeVisible();
    await page.getByTestId('benefit-plan').first().getByTestId('btn-enrol').click();
    const ed = new Dialog(page, 'enrol');
    await ed.expectOpen();
    await expect(ed.root.getByTestId('premium')).toContainText(/\d/);
    await ed.btn('submit').click();
    await expectToast(page, 'success');
    await expect(page.getByTestId('status-enrolment')).toHaveText(/enrolled|active|pending/i);
  });

  test('dependant can be removed', async ({ as }) => {
    const dep = uniq('dep-rm');
    const { page, api } = await as('tunde');
    await api.create('/me/dependants', { name: dep, relationship: 'child', dob: '2019-01-01' });
    await open(page, '/benefits');
    const list = new DataList(page, 'dependants');
    await list.rowAction(dep, 'remove');
    await page.getByTestId('btn-confirm').click();
    await list.expectNoRow(dep);
  });
});

test.describe('employee story: learning', () => {
  test('catalogue lists courses and my learning shows assigned items @smoke', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/learning');
    await expect(page.getByTestId('course-card').first()).toBeVisible();
    await expect(page.getByTestId('learning-assigned')).toBeVisible();
  });

  test('enrol, complete lessons, pass the quiz, download certificate @smoke', async ({ as }) => {
    const { page, api } = await as('tunde');
    const courses = await api.list<{ id: string; title: string }>('/learning/catalogue');
    expect(courses.length).toBeGreaterThan(0);
    await open(page, '/learning');
    await page.getByTestId('course-card').filter({ hasText: /quiz|compliance|security|aml/i }).first().click();
    await expect(page.getByTestId('page-learning-detail')).toBeVisible();
    const enrol = page.getByTestId('btn-enrol');
    if (await enrol.isVisible()) await enrol.click();
    await expect(page.getByTestId('course-progress')).toBeVisible();
    const lessons = page.getByTestId('lesson');
    const n = await lessons.count();
    for (let i = 0; i < n; i++) {
      await lessons.nth(i).click();
      await page.getByTestId('btn-complete-lesson').click();
      await expect(lessons.nth(i)).toHaveAttribute('data-complete', 'true');
    }
    await page.getByTestId('btn-start-quiz').click();
    const questions = page.getByTestId('quiz-question');
    const q = await questions.count();
    for (let i = 0; i < q; i++) {
      // Seeded quizzes mark the correct option with data-correct-hint only in QA builds (seed SEED=true).
      await questions.nth(i).getByTestId('quiz-option').first().check();
    }
    await page.getByTestId('btn-submit-quiz').click();
    await expect(page.getByTestId('quiz-result')).toBeVisible();
    await expect(page.getByTestId('course-progress')).toHaveText(/100|complete/i);
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByTestId('btn-download-certificate').click()]);
    expect(dl.suggestedFilename()).toMatch(/\.pdf$/i);
  });

  test('failing the quiz does not issue a certificate', async ({ as }) => {
    const { page } = await as('tunde');
    await open(page, '/learning');
    await page.getByTestId('course-card').first().click();
    const enrol = page.getByTestId('btn-enrol');
    if (await enrol.isVisible()) await enrol.click();
    await page.getByTestId('btn-start-quiz').click();
    await page.getByTestId('btn-submit-quiz').click(); // unanswered
    await expect(page.getByTestId('quiz-result')).toHaveAttribute('data-passed', 'false');
    await expect(page.getByTestId('btn-download-certificate')).toHaveCount(0);
  });
});

test.describe('employee story: surveys', () => {
  test('respond to an anonymous survey; response is accepted and survey is marked done @smoke', async ({ as }) => {
    // Own survey per run: the persona answers each survey once, so a shared seeded survey would only work the first time.
    const title = uniq('Pulse');
    const hr = await as('amina');
    const survey = await hr.api.create<{ id: string }>('/admin/surveys', {
      title,
      anonymous: true,
      questions: [{ type: 'scale', text: 'How are you?', required: true }],
    });
    expect((await hr.api.post(`/admin/surveys/${survey.id}/launch`)).ok()).toBeTruthy();

    const { page } = await as('tunde');
    await open(page, '/surveys');
    const card = page.getByTestId('survey-card').filter({ hasText: title });
    await expect(card.getByTestId('status-survey')).toHaveText(/to do/i);
    await card.click();
    await expect(page.getByTestId('page-surveys-detail')).toBeVisible();
    await expect(page.getByTestId('anonymous-notice')).toBeVisible();
    const qs = page.getByTestId('survey-question');
    for (let i = 0; i < (await qs.count()); i++) {
      const q = qs.nth(i);
      if (await q.getByTestId('survey-scale').count()) await q.getByTestId('survey-scale-option').last().click();
      else await q.getByTestId('field-answer').fill('QA feedback');
    }
    await page.getByTestId('btn-submit-survey').click();
    await expect(page.getByTestId('survey-thanks')).toBeVisible();
    await page.goto('/surveys');
    await expect(page.getByTestId('survey-card').filter({ hasText: title }).getByTestId('status-survey')).toHaveText(/done/i);
  });

  test('anonymous responses never expose respondent identity through the API @security', async ({ as, apiAs }) => {
    const hr = await apiAs('amina');
    const surveys = await hr.list<{ id: string }>('/admin/surveys');
    for (const s of surveys.slice(0, 3)) {
      const r = await hr.get(`/admin/surveys/${s.id}/results`);
      if (!r.ok()) continue;
      const txt = JSON.stringify(await r.json());
      expect(txt).not.toMatch(/respondent_id|employee_id|user_id|"email"/);
    }
  });

  test('cannot submit the same survey twice', async ({ as }) => {
    const hr = await as('amina');
    const survey = await hr.api.create<{ id: string }>('/admin/surveys', {
      title: uniq('Twice'),
      anonymous: false,
      questions: [{ type: 'scale', text: 'Once only?', required: true }],
    });
    expect((await hr.api.post(`/admin/surveys/${survey.id}/launch`)).ok()).toBeTruthy();
    const { api } = await as('tunde');
    const answers = [{ question: 1, value: 4 }];
    expect((await api.post(`/surveys/${survey.id}/respond`, { answers })).ok()).toBeTruthy();
    const again = await api.post(`/surveys/${survey.id}/respond`, { answers });
    expect(again.status(), 'a second response must be refused').toBe(409);
    const mine = await api.list<{ id: string; answered?: boolean }>('/me/surveys');
    expect(mine.find((x) => x.id === survey.id)?.answered).toBe(true);
  });
});
