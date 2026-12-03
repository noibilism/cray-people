import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { setupMockApi } from '@/test/msw';
import { renderAdmin } from '@/features/ops/testing';
import { coursesHandlers } from '@/mocks/modules/courses';
import { validateFile, COURSE_CONTENT_RULE } from '@/features/ops/files';
import { CoursesView } from './CoursesView';

const server = setupMockApi();

const pdf = () => new File(['%PDF-1.4 x'], 'a.pdf', { type: 'application/pdf' });

describe('file validation', () => {
  it('accepts a real pdf and rejects executables, empty and spoofed files', async () => {
    expect(await validateFile(pdf(), COURSE_CONTENT_RULE)).toBeUndefined();
    expect(await validateFile(new File(['MZ'], 'x.exe'), COURSE_CONTENT_RULE)).toMatch(/not allowed/);
    expect(
      await validateFile(new File([], 'a.pdf', { type: 'application/pdf' }), COURSE_CONTENT_RULE),
    ).toMatch(/empty/);
    expect(
      await validateFile(new File(['MZ90'], 'a.pdf', { type: 'application/pdf' }), COURSE_CONTENT_RULE),
    ).toMatch(/do not match/);
    expect(await validateFile(new File(['x'], 'a.pdf', { type: 'text/html' }), COURSE_CONTENT_RULE)).toMatch(
      /do not match/,
    );
  });
});

describe('CoursesView', () => {
  it('lists courses, publishes a draft, and assigns a published course to a department', async () => {
    server.use(...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<CoursesView />);
    const draft = (await screen.findByText('AML and CFT')).closest('tr') as HTMLElement;
    await user.click(within(draft).getByTestId('btn-publish'));
    await waitFor(() => expect(within(draft).getByTestId('status-course')).toHaveTextContent('Published'));

    await user.click(await within(draft).findByTestId('btn-assign'));
    const dlg = await screen.findByTestId('dialog-assign-course');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-target')).toBeInTheDocument();
    await user.selectOptions(within(dlg).getByTestId('field-target_type'), 'department');
    await user.type(within(dlg).getByTestId('field-target'), 'Nope');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await within(dlg).findByTestId('error-target')).toHaveTextContent('No department');
    await user.clear(within(dlg).getByTestId('field-target'));
    await user.type(within(dlg).getByTestId('field-target'), 'Engineering');
    await user.click(within(dlg).getByTestId('btn-submit'));
    await waitFor(() => expect(screen.queryByTestId('dialog-assign-course')).toBeNull());
  });

  it('creates a course with a quiz and rejects a disallowed upload', async () => {
    server.use(...coursesHandlers);
    const user = userEvent.setup({ applyAccept: false });
    renderAdmin(<CoursesView />);
    await user.click(await screen.findByTestId('btn-new-course'));
    const dlg = await screen.findByTestId('dialog-course');

    await user.upload(within(dlg).getByTestId('field-content-file'), new File(['MZ'], 'x.exe'));
    expect(await within(dlg).findByTestId('error-content-file')).toBeInTheDocument();

    await user.type(within(dlg).getByTestId('field-title'), 'Anti bribery');
    await user.upload(within(dlg).getByTestId('field-content-file'), pdf());
    await waitFor(() => expect(within(dlg).queryByTestId('error-content-file')).toBeNull());
    await user.click(within(dlg).getByTestId('btn-add-question'));
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(within(dlg).getByTestId('error-question')).toBeInTheDocument();
    await user.type(within(dlg).getByTestId('field-question'), 'Is 2+2=4?');
    await user.type(within(dlg).getByTestId('field-option_1'), 'Yes');
    await user.type(within(dlg).getByTestId('field-option_2'), 'No');
    await user.click(within(dlg).getByTestId('btn-submit'));
    expect(await screen.findByRole('cell', { name: /Anti bribery/ })).toBeInTheDocument();
  });

  it('shows compliance heatmap and course stats', async () => {
    server.use(...coursesHandlers);
    const user = userEvent.setup();
    renderAdmin(<CoursesView />);
    await user.click(await screen.findByTestId('tab-compliance'));
    expect(await screen.findByTestId('compliance-heatmap')).toBeInTheDocument();
    await user.click(screen.getByTestId('tab-library'));
    const row = (await screen.findByText('Code of conduct')).closest('tr') as HTMLElement;
    await user.click(within(row).getByTestId('btn-stats'));
    expect(await screen.findByText('Pass rate')).toBeInTheDocument();
  });

  it('hides actions without learning:manage', async () => {
    server.use(...coursesHandlers);
    renderAdmin(<CoursesView />, []);
    await screen.findByText('AML and CFT');
    expect(screen.queryByTestId('btn-new-course')).toBeNull();
    expect(screen.queryByTestId('btn-publish')).toBeNull();
  });
});
