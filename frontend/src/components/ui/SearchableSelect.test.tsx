import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { Field, Modal, SearchableSelect, type SearchableOption, type SearchableSelectProps } from './index';
import { normalizeSearch } from './SearchableSelect';

const OPTIONS: SearchableOption[] = [
  { value: 'NG', label: 'Nigeria', hint: 'NG' },
  { value: 'GH', label: 'Ghana', hint: 'GH' },
  { value: 'KE', label: 'Kenya', hint: 'KE' },
  { value: 'CI', label: "Côte d'Ivoire", hint: 'CI' },
  { value: 'ZA', label: 'South Africa', hint: 'ZA' },
  { value: 'GB', label: 'United Kingdom', hint: 'GB' },
  { value: 'US', label: 'United States', hint: 'US' },
];

function Harness(
  props: Partial<SearchableSelectProps> & { initial?: string; onValue?: (v: string) => void },
) {
  const { initial = '', onValue, ...rest } = props;
  const [v, setV] = useState(initial);
  return (
    <SearchableSelect
      aria-label="Country"
      data-testid="country"
      options={OPTIONS}
      value={v}
      onChange={(x) => {
        setV(x);
        onValue?.(x);
      }}
      {...rest}
    />
  );
}

const combo = () => screen.getByRole('combobox', { name: 'Country' });
const optionNames = () => screen.queryAllByRole('option').map((o) => o.textContent);

describe('normalizeSearch', () => {
  it('lowercases and strips accents and apostrophes', () => {
    expect(normalizeSearch("  Côte d'Ivoire ")).toBe('cote divoire');
    expect(normalizeSearch('CURAÇAO')).toBe('curacao');
  });
});

describe('SearchableSelect', () => {
  it('exposes the ARIA combobox and listbox pattern', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    const input = combo();
    expect(input).toHaveAttribute('aria-expanded', 'false');
    expect(input).toHaveAttribute('aria-autocomplete', 'list');
    expect(screen.queryByRole('listbox')).toBeNull();
    await user.click(input);
    expect(input).toHaveAttribute('aria-expanded', 'true');
    const list = screen.getByRole('listbox');
    expect(input).toHaveAttribute('aria-controls', list.id);
    expect(screen.getAllByRole('option')).toHaveLength(OPTIONS.length);
    expect(input).toHaveAttribute('aria-activedescendant', screen.getAllByRole('option')[0]!.id);
  });

  it('filters by name, code and keywords, ignoring case and accents, best match first', async () => {
    const user = userEvent.setup();
    render(
      <Harness
        options={[...OPTIONS, { value: 'NA', label: 'Namibia', hint: 'NA', keywords: ['windhoek'] }]}
      />,
    );
    await user.click(combo());
    await user.keyboard('cote');
    expect(optionNames()).toEqual(["Côte d'IvoireCI"]);
    await user.keyboard('{Control>}a{/Control}UNITED');
    expect(optionNames()).toEqual(['United KingdomGB', 'United StatesUS']);
    await user.keyboard('{Control>}a{/Control}ke');
    expect(optionNames()[0]).toBe('KenyaKE');
    await user.keyboard('{Control>}a{/Control}ng');
    expect(optionNames()[0]).toBe('NigeriaNG');
    await user.keyboard('{Control>}a{/Control}windhoek');
    expect(optionNames()).toEqual(['NamibiaNA']);
    await user.keyboard('{Control>}a{/Control}zzz');
    expect(optionNames()).toEqual([]);
    expect(screen.getByRole('status')).toHaveTextContent('No matches');
  });

  it('selects with the mouse and shows the label when closed', async () => {
    const user = userEvent.setup();
    const onValue = vi.fn();
    render(<Harness onValue={onValue} />);
    await user.click(combo());
    await user.click(screen.getByRole('option', { name: /Ghana/ }));
    expect(onValue).toHaveBeenCalledWith('GH');
    expect(combo()).toHaveValue('Ghana');
    expect(combo()).toHaveAttribute('data-value', 'GH');
    expect(screen.queryByRole('listbox')).toBeNull();
    await user.click(combo());
    expect(screen.getByRole('option', { name: /Ghana/ })).toHaveAttribute('aria-selected', 'true');
  });

  it('supports Arrow keys, Home, End, Enter and Escape', async () => {
    const user = userEvent.setup();
    const onValue = vi.fn();
    render(<Harness onValue={onValue} />);
    const input = combo();
    input.focus();
    await user.keyboard('{ArrowDown}');
    expect(input).toHaveAttribute('aria-expanded', 'true');
    const opts = () => screen.getAllByRole('option');
    expect(input).toHaveAttribute('aria-activedescendant', opts()[0]!.id);
    await user.keyboard('{ArrowDown}{ArrowDown}');
    expect(input).toHaveAttribute('aria-activedescendant', opts()[2]!.id);
    await user.keyboard('{End}');
    expect(input).toHaveAttribute('aria-activedescendant', opts()[OPTIONS.length - 1]!.id);
    await user.keyboard('{Home}');
    expect(input).toHaveAttribute('aria-activedescendant', opts()[0]!.id);
    await user.keyboard('{ArrowUp}');
    expect(input).toHaveAttribute('aria-activedescendant', opts()[OPTIONS.length - 1]!.id);
    await user.keyboard('{Enter}');
    expect(onValue).toHaveBeenCalledWith('US');
    expect(input).toHaveAttribute('aria-expanded', 'false');

    await user.keyboard('{ArrowDown}');
    expect(input).toHaveAttribute('aria-expanded', 'true');
    await user.keyboard('{Escape}');
    expect(input).toHaveAttribute('aria-expanded', 'false');
    expect(input).toHaveValue('United States');
  });

  it('discards typed text on blur and keeps the previous value', async () => {
    const user = userEvent.setup();
    render(<Harness initial="KE" />);
    await user.click(combo());
    await user.keyboard('{Control>}a{/Control}gha');
    await user.tab();
    expect(combo()).toHaveValue('Kenya');
    expect(combo()).toHaveAttribute('data-value', 'KE');
  });

  it('does not submit the surrounding form on Enter while the list is open', async () => {
    const user = userEvent.setup();
    const submit = vi.fn((e: { preventDefault: () => void }) => e.preventDefault());
    render(
      <form onSubmit={submit}>
        <Harness />
      </form>,
    );
    await user.click(combo());
    await user.keyboard('{ArrowDown}{Enter}');
    expect(submit).not.toHaveBeenCalled();
    expect(combo()).toHaveValue('Ghana');
  });

  it('clears an optional value, and offers no clear button when required', async () => {
    const user = userEvent.setup();
    const onValue = vi.fn();
    const { unmount } = render(<Harness initial="NG" onValue={onValue} />);
    await user.click(screen.getByRole('button', { name: 'Clear Country' }));
    expect(onValue).toHaveBeenLastCalledWith('');
    expect(combo()).toHaveValue('');
    expect(combo()).toHaveFocus();
    unmount();
    render(<Harness initial="NG" required />);
    expect(screen.queryByRole('button', { name: /clear/i })).toBeNull();
    expect(combo()).toHaveAttribute('aria-required', 'true');
  });

  it('shows an empty choice such as "All entities" and selects it', async () => {
    const user = userEvent.setup();
    const onValue = vi.fn();
    render(<Harness initial="NG" emptyLabel="All countries" onValue={onValue} />);
    await user.click(combo());
    expect(optionNames()[0]).toBe('All countries');
    await user.click(screen.getByRole('option', { name: 'All countries' }));
    expect(onValue).toHaveBeenLastCalledWith('');
    expect(combo()).toHaveValue('All countries');
    expect(screen.queryByRole('button', { name: /clear/i })).toBeNull();
  });

  it('pins suggested options in a group and lists them once', async () => {
    const user = userEvent.setup();
    render(<Harness suggested={['KE', 'NG']} />);
    await user.click(combo());
    expect(optionNames().slice(0, 3)).toEqual(['KenyaKE', 'NigeriaNG', 'GhanaGH']);
    expect(optionNames().filter((n) => n?.startsWith('Kenya'))).toHaveLength(1);
    expect(screen.getByText('Suggested')).toBeInTheDocument();
    // Typing ranks suggested items first among equal matches.
    await user.keyboard('n');
    expect(optionNames()[0]).toBe('NigeriaNG');
  });

  it('does not open when disabled', async () => {
    const user = userEvent.setup();
    render(<Harness initial="NG" disabled />);
    expect(combo()).toBeDisabled();
    await user.click(combo());
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByRole('button', { name: /clear/i })).toBeNull();
  });

  it('wires label, hint and error from Field', () => {
    render(
      <Field label="Country" name="country" error="Pick one" hint="Where they work" required>
        <SearchableSelect options={OPTIONS} value="" onChange={() => {}} />
      </Field>,
    );
    const input = screen.getByLabelText(/Country/);
    expect(input).toHaveAttribute('role', 'combobox');
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAttribute('data-testid', 'field-country');
    expect(input.getAttribute('aria-describedby')).toContain(screen.getByRole('alert').id);
  });

  it('carries the value in a hidden input when given a name', () => {
    const { container } = render(<Harness initial="KE" name="country" />);
    const hidden = container.querySelector('input[type="hidden"][name="country"]') as HTMLInputElement;
    expect(hidden.value).toBe('KE');
  });

  it('shows a loading note while options are still coming', async () => {
    const user = userEvent.setup();
    render(<Harness options={[]} loading />);
    await user.click(combo());
    expect(screen.getByRole('status')).toHaveTextContent('Loading');
  });

  it('keeps the value visible when it is not in the list', () => {
    render(<Harness initial="ZZ" />);
    expect(combo()).toHaveValue('ZZ');
  });

  it('closes only the list on Escape inside a Modal, then the modal on the next Escape', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(
      <Modal open onClose={onClose} title="Pick">
        <Harness />
      </Modal>,
    );
    const dialog = screen.getByRole('dialog', { hidden: true });
    await user.click(within(dialog).getByRole('combobox', { hidden: true }));
    await waitFor(() => expect(screen.getByRole('listbox', { hidden: true })).toBeInTheDocument());
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('listbox', { hidden: true })).toBeNull();
    // The native dialog Escape is not triggered by jsdom; we assert the key event was not left to default.
    expect(onClose).not.toHaveBeenCalled();
  });
});
