'use client';

import {
  forwardRef,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react';
import { cn } from '@/lib/cn';
import { useFieldProps } from './Form';
import { Icon } from './Icon';

export interface SearchableOption {
  /** Stored value (an id or an ISO code). Never the empty string: use `emptyLabel` for "no selection". */
  value: string;
  /** Text shown in the list and in the closed control. */
  label: string;
  /** Short secondary text on the right, such as the ISO code or a currency. Also searched. */
  hint?: string | undefined;
  /** Extra words that should match, such as a symbol or an old name. */
  keywords?: string[] | undefined;
  disabled?: boolean | undefined;
}

export interface SearchableSelectProps {
  options: readonly SearchableOption[];
  /** Selected value; `''` means nothing selected. */
  value: string;
  onChange: (value: string) => void;
  /** Form field name: rendered on a hidden input so native form posts carry the value. */
  name?: string | undefined;
  id?: string | undefined;
  /** Accessible name when the control is not inside a `<label htmlFor>` (toolbar filters). */
  'aria-label'?: string | undefined;
  'aria-labelledby'?: string | undefined;
  'aria-describedby'?: string | undefined;
  'aria-invalid'?: boolean | 'true' | 'false' | undefined;
  /** Goes on the text input (the combobox), e.g. `field-country` or `filter-entity`. */
  'data-testid'?: string | undefined;
  /** Shown while nothing is selected. */
  placeholder?: string | undefined;
  /**
   * Label of an extra first choice whose value is `''`, such as "All entities" or "Keep current entity".
   * When set, it is shown as the selected text while value is empty and no clear button is needed.
   */
  emptyLabel?: string | undefined;
  /** Values pinned in a "Suggested" group at the top while the search box is empty, and ranked first when it is not. */
  suggested?: readonly string[] | undefined;
  suggestedLabel?: string | undefined;
  /** Heading of the non-pinned group shown under "Suggested". */
  groupLabel?: string | undefined;
  /** Show a clear button when a value is selected. Defaults to true when not `required` and no `emptyLabel`. */
  clearable?: boolean | undefined;
  required?: boolean | undefined;
  disabled?: boolean | undefined;
  invalid?: boolean | undefined;
  /** Options are still being fetched. */
  loading?: boolean | undefined;
  noResultsLabel?: string | undefined;
  className?: string | undefined;
  /** Fires when the list opens or closes (useful for tests and analytics). */
  onOpenChange?: ((open: boolean) => void) | undefined;
}

/** Lower case and strip accents so "cote" finds "Côte d'Ivoire". */
export function normalizeSearch(s: string): string {
  return s.normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[’']/g, '').toLowerCase().trim();
}

interface Prepared {
  opt: SearchableOption;
  name: string;
  code: string;
  extra: string[];
}

/** 0 = no match. Higher is better: exact code, code prefix, name prefix, word prefix, substring. */
function score(p: Prepared, q: string): number {
  if (p.code === q) return 100;
  if (p.name === q) return 95;
  if (p.name.startsWith(q)) return 80;
  if (p.code.startsWith(q)) return 70;
  if (p.name.split(/[\s,()/-]+/).some((w) => w.startsWith(q))) return 60;
  if (p.name.includes(q)) return 40;
  if (p.extra.some((e) => e.includes(q))) return 30;
  return 0;
}

const EMPTY_KEY = '__empty__';

type Row =
  | { kind: 'option'; key: string; opt: SearchableOption; isEmpty?: boolean }
  | { kind: 'heading'; key: string; label: string };

/**
 * Accessible type-ahead select (ARIA 1.2 combobox with a listbox popup).
 * - Type to filter (case and accent insensitive, matches label, code and keywords).
 * - Arrow keys, Home, End, Enter, Escape, Tab. Escape never closes a surrounding dialog while the list is open.
 * - The popup is `position: fixed` and rendered next to the input (not in a portal), so it is not clipped by
 *   the scrolling body of a Modal or Drawer and it stays in the dialog's top layer.
 */
export const SearchableSelect = forwardRef<HTMLInputElement, SearchableSelectProps>(function SearchableSelect(
  {
    options,
    value,
    onChange,
    name,
    id: idProp,
    'aria-label': ariaLabel,
    'aria-labelledby': ariaLabelledBy,
    'aria-describedby': describedByProp,
    'aria-invalid': invalidProp,
    'data-testid': testId,
    placeholder = 'Select',
    emptyLabel,
    suggested,
    suggestedLabel = 'Suggested',
    groupLabel = 'All',
    clearable,
    required,
    disabled,
    invalid,
    loading,
    noResultsLabel = 'No matches',
    className,
    onOpenChange,
  },
  ref,
) {
  const field = useFieldProps() as {
    id?: string;
    'aria-describedby'?: string | undefined;
    'aria-invalid'?: true | undefined;
    'data-testid'?: string;
  };
  const autoId = useId();
  const id = idProp ?? field.id ?? autoId;
  const listId = `${id}-listbox`;
  const optId = (i: number) => `${id}-opt-${i}`;
  const describedBy = describedByProp ?? field['aria-describedby'];
  const isInvalid =
    invalid || invalidProp === true || invalidProp === 'true' || field['aria-invalid'] === true;
  const inputTestId = testId ?? field['data-testid'];

  const inputRef = useRef<HTMLInputElement>(null);
  useImperativeHandle(ref, () => inputRef.current as HTMLInputElement);
  const wrapRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLUListElement>(null);

  const [open, setOpenState] = useState(false);
  /** `null` = the user has not typed since opening: show the selected label and the full list. */
  const [query, setQuery] = useState<string | null>(null);
  const [active, setActive] = useState(0);
  const [pos, setPos] = useState<{
    top: number;
    left: number;
    width: number;
    maxH: number;
    up: boolean;
  } | null>(null);

  const setOpen = useCallback(
    (next: boolean) => {
      setOpenState((cur) => {
        if (cur !== next) onOpenChange?.(next);
        return next;
      });
    },
    [onOpenChange],
  );

  const prepared = useMemo<Prepared[]>(
    () =>
      options.map((opt) => ({
        opt,
        name: normalizeSearch(opt.label),
        code: normalizeSearch(opt.hint ?? opt.value),
        extra: [normalizeSearch(opt.value), ...(opt.keywords ?? []).map(normalizeSearch)],
      })),
    [options],
  );

  const selected = options.find((o) => o.value === value);
  const closedText = selected
    ? selected.label
    : value === '' && emptyLabel
      ? emptyLabel
      : value && !loading
        ? value
        : '';

  const suggestedSet = useMemo(() => new Set(suggested ?? []), [suggested]);

  const rows = useMemo<Row[]>(() => {
    const out: Row[] = [];
    const q = normalizeSearch(query ?? '');
    const emptyRow: Row | null = emptyLabel
      ? { kind: 'option', key: EMPTY_KEY, opt: { value: '', label: emptyLabel }, isEmpty: true }
      : null;
    if (!q) {
      if (emptyRow) out.push(emptyRow);
      const pinned = (suggested ?? [])
        .map((v) => prepared.find((p) => p.opt.value === v))
        .filter((p): p is Prepared => Boolean(p));
      if (pinned.length) {
        out.push({ kind: 'heading', key: 'h-suggested', label: suggestedLabel });
        for (const p of pinned) out.push({ kind: 'option', key: `o-${p.opt.value}`, opt: p.opt });
        out.push({ kind: 'heading', key: 'h-all', label: groupLabel });
      }
      for (const p of prepared) {
        if (pinned.length && suggestedSet.has(p.opt.value)) continue;
        out.push({ kind: 'option', key: `o-${p.opt.value}`, opt: p.opt });
      }
      return out;
    }
    const scored = prepared
      .map((p, i) => ({ p, i, s: score(p, q) + (suggestedSet.has(p.opt.value) ? 5 : 0) }))
      .filter((x) => score(x.p, q) > 0)
      .sort((a, b) => b.s - a.s || a.i - b.i);
    for (const x of scored) out.push({ kind: 'option', key: `o-${x.p.opt.value}`, opt: x.p.opt });
    return out;
  }, [prepared, query, emptyLabel, suggested, suggestedSet, suggestedLabel, groupLabel]);

  const optionRows = useMemo(
    () => rows.filter((r): r is Extract<Row, { kind: 'option' }> => r.kind === 'option'),
    [rows],
  );

  // Keep the highlighted row valid and start on the selected option when the list opens.
  useEffect(() => {
    if (!open) return;
    setActive((a) => Math.min(Math.max(a, 0), Math.max(optionRows.length - 1, 0)));
  }, [open, optionRows.length]);

  const openList = useCallback(() => {
    if (disabled) return;
    setOpen(true);
    const idx = optionRows.findIndex((r) => r.opt.value === value && !(r.isEmpty && value !== ''));
    setActive(idx >= 0 ? idx : 0);
  }, [disabled, optionRows, setOpen, value]);

  const close = useCallback(() => {
    setOpen(false);
    setQuery(null);
  }, [setOpen]);

  const choose = useCallback(
    (opt: SearchableOption) => {
      if (opt.disabled) return;
      onChange(opt.value);
      close();
    },
    [onChange, close],
  );

  // Position the fixed popup under (or over) the control, and follow scroll and resize.
  const place = useCallback(() => {
    const el = wrapRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const vh = window.innerHeight;
    const below = vh - r.bottom - 8;
    const above = r.top - 8;
    const up = below < 200 && above > below;
    const maxH = Math.max(120, Math.min(288, up ? above : below));
    setPos({ top: up ? r.top : r.bottom, left: r.left, width: r.width, maxH, up });
  }, []);

  useLayoutEffect(() => {
    if (!open) return;
    place();
    const onMove = () => place();
    window.addEventListener('resize', onMove);
    window.addEventListener('scroll', onMove, true);
    return () => {
      window.removeEventListener('resize', onMove);
      window.removeEventListener('scroll', onMove, true);
    };
  }, [open, place, rows.length]);

  // Scroll the highlighted option into view.
  useEffect(() => {
    if (!open) return;
    const el = document.getElementById(optId(active));
    el?.scrollIntoView?.({ block: 'nearest' });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active, open]);

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (disabled) return;
    const last = optionRows.length - 1;
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault();
        if (!open) openList();
        else setActive((a) => (a >= last ? 0 : a + 1));
        break;
      case 'ArrowUp':
        e.preventDefault();
        if (!open) openList();
        else setActive((a) => (a <= 0 ? last : a - 1));
        break;
      case 'Home':
        if (open) {
          e.preventDefault();
          setActive(0);
        }
        break;
      case 'End':
        if (open) {
          e.preventDefault();
          setActive(Math.max(last, 0));
        }
        break;
      case 'PageDown':
        if (open) {
          e.preventDefault();
          setActive((a) => Math.min(a + 8, Math.max(last, 0)));
        }
        break;
      case 'PageUp':
        if (open) {
          e.preventDefault();
          setActive((a) => Math.max(a - 8, 0));
        }
        break;
      case 'Enter':
        if (open) {
          // Never submit the surrounding form from the list.
          e.preventDefault();
          const row = optionRows[active];
          if (row) choose(row.opt);
        }
        break;
      case 'Escape':
        if (open) {
          // Keep an enclosing <dialog> open: the first Escape only closes the list.
          e.preventDefault();
          e.stopPropagation();
          close();
        }
        break;
      case 'Tab':
        close();
        break;
      default:
    }
  };

  const showClear = (clearable ?? (!required && !emptyLabel)) && value !== '' && !disabled;
  const inputValue = open && query !== null ? query : closedText;
  const activeId = open && optionRows[active] ? optId(active) : undefined;

  // Map each option row to its index among options, for ids and highlighting.
  let optionIndex = -1;

  return (
    <div ref={wrapRef} className={cn('relative min-w-0', className)} data-searchable-select="">
      {name ? <input type="hidden" name={name} value={value} /> : null}
      <input
        ref={inputRef}
        id={id}
        type="text"
        role="combobox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={activeId}
        aria-autocomplete="list"
        aria-haspopup="listbox"
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-describedby={describedBy}
        aria-invalid={isInvalid || undefined}
        aria-required={required || undefined}
        data-testid={inputTestId}
        data-value={value}
        autoComplete="off"
        autoCorrect="off"
        autoCapitalize="off"
        spellCheck={false}
        disabled={disabled}
        placeholder={emptyLabel ? undefined : placeholder}
        value={inputValue}
        onFocus={(e) => e.currentTarget.select()}
        onClick={() => {
          if (!open) openList();
        }}
        onChange={(e) => {
          setQuery(e.target.value);
          setActive(0);
          if (!open) setOpen(true);
        }}
        onBlur={() => close()}
        onKeyDown={onKeyDown}
        className={cn(
          'h-11 w-full rounded-ctl border bg-white pl-3 text-sm font-medium text-navy placeholder:text-faint sm:h-10',
          'disabled:cursor-not-allowed disabled:bg-soft disabled:text-muted',
          showClear ? 'pr-[76px] sm:pr-[68px]' : 'pr-9',
          isInvalid ? 'border-bad-dot' : 'border-[#D5E2F5]',
        )}
      />
      {showClear ? (
        <button
          type="button"
          aria-label={ariaLabel ? `Clear ${ariaLabel}` : 'Clear selection'}
          data-testid={inputTestId ? `${inputTestId}-clear` : undefined}
          // Keep focus in the input so blur does not close the list before the click lands.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => {
            onChange('');
            setQuery(null);
            inputRef.current?.focus();
          }}
          className="absolute right-8 top-0 flex h-11 w-11 items-center justify-center rounded-ctl text-muted hover:text-navy sm:h-10 sm:w-9"
        >
          <Icon name="x" size={14} />
        </button>
      ) : null}
      <span
        aria-hidden="true"
        className="pointer-events-none absolute right-3 top-0 flex h-11 items-center text-muted sm:h-10"
      >
        <svg
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2.5"
          strokeLinecap="round"
        >
          <path d="M6 9l6 6 6-6" />
        </svg>
      </span>
      {open && pos ? (
        <div
          className="fixed z-[100] overflow-hidden rounded-ctl border border-line bg-white shadow-pop"
          style={{
            left: pos.left,
            width: pos.width,
            ...(pos.up ? { bottom: window.innerHeight - pos.top + 4 } : { top: pos.top + 4 }),
            maxHeight: pos.maxH,
          }}
          // Mouse down inside the popup (including its scrollbar) must not blur the input.
          onMouseDown={(e) => e.preventDefault()}
        >
          <ul
            ref={listRef}
            id={listId}
            role="listbox"
            aria-label={ariaLabel ?? 'Options'}
            className="overflow-y-auto overscroll-contain py-1"
            style={{ maxHeight: pos.maxH - 2 }}
          >
            {rows.map((row) => {
              if (row.kind === 'heading') {
                return (
                  <li
                    key={row.key}
                    role="presentation"
                    className="px-3 pb-1 pt-2 text-[11px] font-extrabold uppercase tracking-wide text-faint"
                  >
                    {row.label}
                  </li>
                );
              }
              optionIndex += 1;
              const i = optionIndex;
              const isSel = row.opt.value === value;
              return (
                <li
                  key={row.key}
                  id={optId(i)}
                  role="option"
                  aria-selected={isSel}
                  aria-disabled={row.opt.disabled || undefined}
                  data-value={row.opt.value}
                  onClick={() => choose(row.opt)}
                  onMouseMove={() => active !== i && setActive(i)}
                  className={cn(
                    'flex min-h-[44px] cursor-pointer items-center justify-between gap-3 px-3 py-2 text-sm sm:min-h-[36px]',
                    i === active && 'bg-tint',
                    isSel ? 'font-extrabold text-navy' : 'font-medium text-navy',
                    row.opt.disabled && 'cursor-not-allowed opacity-50',
                  )}
                >
                  <span className="min-w-0 truncate">{row.opt.label}</span>
                  {row.opt.hint ? (
                    <span className="flex-none text-xs font-semibold text-muted">{row.opt.hint}</span>
                  ) : null}
                </li>
              );
            })}
          </ul>
          {optionRows.length === 0 ? (
            <div role="status" className="px-3 py-3 text-sm text-muted">
              {loading ? 'Loading' : noResultsLabel}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
});
