'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { cn } from '@/lib/cn';
import { Icon, type IconName } from './Icon';

export interface CommandItem {
  id: string;
  label: string;
  group?: string;
  hint?: string;
  icon?: IconName;
  href?: string;
  onSelect?: () => void;
  keywords?: string;
}

export function filterCommands(items: CommandItem[], q: string): CommandItem[] {
  const needle = q.trim().toLowerCase();
  if (!needle) return items;
  return items.filter((i) =>
    `${i.label} ${i.group ?? ''} ${i.keywords ?? ''}`.toLowerCase().includes(needle),
  );
}

/** Global ⌘K / Ctrl+K palette. Controlled via `open`; use <CommandPaletteTrigger> for the header field. */
export function CommandPalette({
  items,
  open,
  onOpenChange,
  placeholder = 'Search or jump to…',
}: {
  items: CommandItem[];
  open: boolean;
  onOpenChange: (o: boolean) => void;
  placeholder?: string;
}) {
  const router = useRouter();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const [q, setQ] = useState('');
  const [active, setActive] = useState(0);
  const listId = useId();
  const results = useMemo(() => filterCommands(items, q), [items, q]);

  useEffect(() => {
    const d = dialogRef.current;
    if (!d) return;
    if (open && !d.open) {
      d.showModal();
      setQ('');
      setActive(0);
    }
    if (!open && d.open) d.close();
  }, [open]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        onOpenChange(!open);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onOpenChange]);

  const run = (item: CommandItem) => {
    onOpenChange(false);
    if (item.onSelect) item.onSelect();
    else if (item.href) router.push(item.href);
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActive((a) => Math.min(a + 1, results.length - 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === 'Enter') {
      const item = results[active];
      if (item) {
        e.preventDefault();
        run(item);
      }
    }
  };

  let lastGroup: string | undefined;
  return (
    <dialog
      ref={dialogRef}
      aria-label="Command palette"
      onClose={() => onOpenChange(false)}
      onClick={(e) => e.target === dialogRef.current && onOpenChange(false)}
      className="mt-[12vh] w-[min(600px,calc(100vw-24px))] rounded-2xl bg-white p-0 text-navy shadow-pop open:animate-slide-up"
    >
      {open ? (
        <div onKeyDown={onKeyDown}>
          <div className="flex items-center gap-3 border-b border-line px-4">
            <Icon name="search" className="text-faint" />
            <input
              autoFocus
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={results[active] ? `${listId}-${results[active]?.id}` : undefined}
              aria-label="Search commands"
              value={q}
              onChange={(e) => {
                setQ(e.target.value);
                setActive(0);
              }}
              placeholder={placeholder}
              className="h-14 flex-1 bg-transparent text-[15px] font-medium outline-none placeholder:text-faint"
            />
            <kbd className="rounded-md border border-[#D5E2F5] px-1.5 py-0.5 text-[11px] font-bold text-faint">
              Esc
            </kbd>
          </div>
          <ul id={listId} role="listbox" aria-label="Results" className="max-h-[50vh] overflow-y-auto p-2">
            {results.length === 0 ? (
              <li className="px-3 py-8 text-center text-sm text-muted" role="option" aria-selected="false">
                No results for “{q}”
              </li>
            ) : (
              results.map((r, i) => {
                const header = r.group && r.group !== lastGroup ? r.group : null;
                lastGroup = r.group;
                return (
                  <li key={r.id} role="presentation">
                    {header ? (
                      <p className="px-3 pb-1 pt-2 text-[11px] font-bold uppercase tracking-wider text-faint">
                        {header}
                      </p>
                    ) : null}
                    <div
                      id={`${listId}-${r.id}`}
                      role="option"
                      aria-selected={i === active}
                      tabIndex={-1}
                      onMouseMove={() => setActive(i)}
                      onClick={() => run(r)}
                      className={cn(
                        'flex cursor-pointer items-center gap-3 rounded-lg px-3 py-2.5 text-sm font-semibold',
                        i === active ? 'bg-tint' : '',
                      )}
                    >
                      {r.icon ? <Icon name={r.icon} className="text-royal" /> : null}
                      <span className="flex-1 truncate">{r.label}</span>
                      {r.hint ? <span className="font-mono text-xs text-faint">{r.hint}</span> : null}
                    </div>
                  </li>
                );
              })
            )}
          </ul>
        </div>
      ) : null}
    </dialog>
  );
}

export function CommandPaletteTrigger({
  onClick,
  placeholder,
}: {
  onClick: () => void;
  placeholder: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={`${placeholder} (Command K)`}
      className="flex h-10 w-full max-w-[520px] items-center gap-2.5 rounded-ctl border border-[#D5E2F5] bg-page px-3 text-left text-sm font-medium text-faint"
    >
      <Icon name="search" size={16} />
      <span className="flex-1 truncate">{placeholder}</span>
      <kbd className="rounded-md border border-[#D5E2F5] bg-white px-1.5 py-0.5 text-[11px] font-bold">
        ⌘ K
      </kbd>
    </button>
  );
}
