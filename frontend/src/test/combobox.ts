import { screen, waitFor } from '@testing-library/react';

/**
 * Choose an option in a SearchableSelect the way a person does: open it, optionally type to filter, click the option.
 * `by: 'value'` matches the stored value (id or code); `by: 'label'` matches the visible text.
 */
export async function pickOption(
  user: { click: (el: Element) => Promise<unknown>; keyboard: (keys: string) => Promise<unknown> },
  combo: HTMLElement,
  match: string | RegExp,
  opts: { by?: 'value' | 'label'; type?: string } = {},
): Promise<void> {
  await user.click(combo);
  if (opts.type) await user.keyboard(opts.type);
  const by = opts.by ?? 'label';
  const option = await waitFor(() => {
    const all = screen.getAllByRole('option');
    const hit = all.find((o) =>
      by === 'value'
        ? o.getAttribute('data-value') === match
        : typeof match === 'string'
          ? o.textContent?.startsWith(match)
          : match.test(o.textContent ?? ''),
    );
    if (!hit) throw new Error(`No option ${String(match)} among ${all.map((o) => o.textContent).join(', ')}`);
    return hit;
  });
  await user.click(option);
}

/** The value a SearchableSelect currently holds. */
export const comboValue = (combo: HTMLElement) => combo.getAttribute('data-value') ?? '';
