'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import type { CommandItem } from '@/components/ui/CommandPalette';
import { useDebounced } from '@/components/ui/FilterBar';
import { Icon, type IconName } from '@/components/ui/Icon';
import { Spinner } from '@/components/ui/Button';
import { cn } from '@/lib/cn';
import { errorMessage } from '@/lib/errors';
import { useGlobalSearch } from '@/features/intranet/hooks';
import { SEARCH_GROUPS, type SearchGroupKey } from '@/features/intranet/schemas';
import { internalHref } from '@/features/shared';

interface Row {
  id: string;
  label: string;
  sub?: string | null;
  href: string;
  icon: IconName;
}
interface Group {
  key: string;
  label: string;
  rows: Row[];
}

const GROUP_META: Record<SearchGroupKey, { label: string; icon: IconName }> = {
  people: { label: 'People', icon: 'user' },
  policies: { label: 'Policies', icon: 'lib' },
  courses: { label: 'Courses', icon: 'book' },
  news: { label: 'News', icon: 'doc' },
};

const hrefFor = (key: SearchGroupKey, id: string, given: string | null) =>
  internalHref(given) ??
  (key === 'people'
    ? `/directory?person=${encodeURIComponent(id)}`
    : key === 'policies'
      ? `/policies?doc=${encodeURIComponent(id)}`
      : key === 'courses'
        ? `/learning/${encodeURIComponent(id)}`
        : `/news/${encodeURIComponent(id)}`);

/** Builds the grouped result model: matching shortcuts first, then server results. */
export function useSearchModel(q: string, commands: CommandItem[]) {
  const term = useDebounced(q, 250);
  const search = useGlobalSearch(term);
  const groups = useMemo<Group[]>(() => {
    const needle = q.trim().toLowerCase();
    const out: Group[] = [];
    const cmds = commands
      .filter((c) => c.href)
      .filter(
        (c) => !needle || `${c.label} ${c.group ?? ''} ${c.keywords ?? ''}`.toLowerCase().includes(needle),
      )
      .slice(0, needle ? 5 : 6)
      .map<Row>((c) => ({
        id: `cmd-${c.id}`,
        label: c.label,
        sub: c.group,
        href: c.href as string,
        icon: c.icon ?? 'link',
      }));
    if (cmds.length) out.push({ key: 'commands', label: 'Go to', rows: cmds });
    if (needle && search.data) {
      for (const key of SEARCH_GROUPS) {
        const rows = search.data[key].map<Row>((i) => ({
          id: `${key}-${i.id}`,
          label: i.title,
          sub: i.subtitle,
          href: hrefFor(key, i.id, i.href),
          icon: GROUP_META[key].icon,
        }));
        if (rows.length) out.push({ key, label: GROUP_META[key].label, rows });
      }
    }
    return out;
  }, [q, commands, search.data]);
  const pending = q.trim().length > 0 && (term !== q || search.isFetching);
  return { groups, flat: groups.flatMap((g) => g.rows), search, pending };
}

export function SearchPanel({
  model,
  q,
  active,
  onPick,
  onHover,
  listId,
}: {
  model: ReturnType<typeof useSearchModel>;
  q: string;
  active: number;
  onPick: (r: Row) => void;
  onHover: (i: number) => void;
  listId: string;
}) {
  let idx = -1;
  const empty = q.trim() && !model.pending && !model.search.isError && model.flat.length === 0;
  return (
    <div data-testid="search-results" className="max-h-[60vh] overflow-y-auto p-2">
      <ul id={listId} role="listbox" aria-label="Search results">
        {model.groups.map((g) => (
          <li key={g.key} role="presentation" data-testid={`search-group-${g.key}`}>
            <p className="px-3 pb-1 pt-2 text-[11px] font-bold uppercase tracking-wider text-faint">
              {g.label}
            </p>
            <ul role="presentation">
              {g.rows.map((r) => {
                idx += 1;
                const i = idx;
                return (
                  <li
                    key={r.id}
                    id={`${listId}-${i}`}
                    role="option"
                    aria-selected={i === active}
                    tabIndex={-1}
                    data-testid="search-result"
                    onMouseDown={(e) => e.preventDefault()}
                    onMouseMove={() => onHover(i)}
                    onClick={() => onPick(r)}
                    className={cn(
                      'flex min-h-11 cursor-pointer items-center gap-3 rounded-lg px-3 py-2 text-sm font-semibold',
                      i === active && 'bg-tint',
                    )}
                  >
                    <Icon name={r.icon} className="flex-none text-royal" size={16} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate">{r.label}</span>
                      {r.sub && g.key !== 'commands' ? (
                        <span className="block truncate text-xs font-medium text-muted">{r.sub}</span>
                      ) : null}
                    </span>
                  </li>
                );
              })}
            </ul>
          </li>
        ))}
      </ul>
      {model.pending && model.flat.length === 0 ? (
        <p role="status" className="flex items-center gap-2 px-3 py-6 text-sm text-muted">
          <Spinner /> Searching
        </p>
      ) : null}
      {model.search.isError ? (
        <p role="alert" className="px-3 py-3 text-sm font-semibold text-bad">
          Search is unavailable. {errorMessage(model.search.error)}
        </p>
      ) : null}
      {empty ? <p className="px-3 py-6 text-center text-sm text-muted">No results for “{q.trim()}”</p> : null}
    </div>
  );
}

function useKeyNav(model: ReturnType<typeof useSearchModel>, onPick: (r: Row) => void) {
  const [active, setActive] = useState(0);
  useEffect(() => setActive(0), [model.flat.length]);
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActive((a) => Math.min(a + 1, Math.max(model.flat.length - 1, 0)));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === 'Enter') {
      const r = model.flat[active];
      if (r) {
        e.preventDefault();
        onPick(r);
      }
    }
  };
  return { active, setActive, onKeyDown };
}

/** Desktop header search: an input with a results popover. ⌘K / Ctrl+K focuses it. */
export function GlobalSearch({
  commands,
  placeholder = 'Search people, policies, courses',
}: {
  commands: CommandItem[];
  placeholder?: string;
}) {
  const router = useRouter();
  const [q, setQ] = useState('');
  const [open, setOpen] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const boxRef = useRef<HTMLDivElement>(null);
  const listId = useId();
  const model = useSearchModel(q, commands);
  const pick = (r: Row) => {
    setOpen(false);
    setQ('');
    inputRef.current?.blur();
    router.push(r.href);
  };
  const { active, setActive, onKeyDown } = useKeyNav(model, pick);

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        inputRef.current?.focus();
        setOpen(true);
      }
    };
    const onDown = (e: MouseEvent) => {
      if (boxRef.current && !boxRef.current.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener('keydown', onKey);
    document.addEventListener('mousedown', onDown);
    return () => {
      window.removeEventListener('keydown', onKey);
      document.removeEventListener('mousedown', onDown);
    };
  }, []);

  return (
    <div ref={boxRef} role="search" className="relative w-full max-w-[520px]">
      <div className="flex h-10 items-center gap-2.5 rounded-ctl border border-[#D5E2F5] bg-page px-3 focus-within:outline focus-within:outline-[3px] focus-within:outline-offset-2 focus-within:outline-royal">
        <Icon name="search" size={16} className="text-faint" />
        <input
          ref={inputRef}
          data-testid="search-global"
          role="combobox"
          aria-expanded={open}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={open && model.flat[active] ? `${listId}-${active}` : undefined}
          aria-label={`${placeholder} (Command K)`}
          autoComplete="off"
          value={q}
          placeholder={placeholder}
          onChange={(e) => {
            setQ(e.target.value);
            setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              setOpen(false);
              return;
            }
            onKeyDown(e);
          }}
          className="min-w-0 flex-1 bg-transparent text-sm font-medium outline-none placeholder:text-faint"
        />
        <kbd className="rounded-md border border-[#D5E2F5] bg-white px-1.5 py-0.5 text-[11px] font-bold text-faint">
          ⌘ K
        </kbd>
      </div>
      {open ? (
        <div className="absolute inset-x-0 top-12 z-40 rounded-xl border border-line bg-white shadow-pop">
          <SearchPanel
            model={model}
            q={q}
            active={active}
            onPick={pick}
            onHover={setActive}
            listId={listId}
          />
        </div>
      ) : null}
    </div>
  );
}

/** Phone search: icon button opening a full-screen sheet. */
export function MobileSearch({ commands }: { commands: CommandItem[] }) {
  const router = useRouter();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState('');
  const listId = useId();
  const model = useSearchModel(q, commands);
  const close = () => {
    setOpen(false);
    setQ('');
  };
  const pick = (r: Row) => {
    close();
    router.push(r.href);
  };
  const { active, setActive, onKeyDown } = useKeyNav(model, pick);

  useEffect(() => {
    const d = dialogRef.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label="Search"
        className="flex h-11 w-11 items-center justify-center rounded-ctl text-navy"
      >
        <Icon name="search" />
      </button>
      <dialog
        ref={dialogRef}
        aria-label="Search"
        onClose={close}
        className="m-0 h-dvh max-h-none w-screen max-w-none bg-white p-0 text-navy"
      >
        {open ? (
          <div className="flex h-full flex-col" onKeyDown={onKeyDown}>
            <div className="pt-safe flex items-center gap-2 border-b border-line px-3 py-2">
              <input
                data-testid="search-global-mobile"
                role="combobox"
                aria-expanded="true"
                aria-controls={listId}
                aria-label="Search people, policies, courses"
                autoFocus
                autoComplete="off"
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Search people, policies, courses"
                className="h-11 min-w-0 flex-1 rounded-ctl border border-[#D5E2F5] bg-page px-3 text-base font-medium placeholder:text-faint"
              />
              <button type="button" onClick={close} className="h-11 px-3 text-sm font-bold text-royal">
                Cancel
              </button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto">
              <SearchPanel
                model={model}
                q={q}
                active={active}
                onPick={pick}
                onHover={setActive}
                listId={listId}
              />
            </div>
          </div>
        ) : null}
      </dialog>
    </>
  );
}
