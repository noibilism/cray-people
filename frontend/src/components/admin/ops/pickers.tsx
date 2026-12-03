'use client';

import { useEffect, useId, useState } from 'react';
import { Fld } from './forms';
import { Input } from '@/components/ui';
import { useDebounced } from '@/components/ui/FilterBar';
import { searchPeople, type PersonRef, type Ref } from '@/features/ops/lookups';
import { useQuery } from '@tanstack/react-query';

/** Type-ahead person search. `onPick` fires when a suggestion is chosen. Test id `field-<name>`. */
export function PersonPicker({
  name = 'employee',
  label = 'Person',
  value,
  onChange,
  onPick,
  error,
  required,
}: {
  name?: string;
  label?: string;
  value: string;
  onChange: (text: string) => void;
  onPick: (p: PersonRef | null) => void;
  error?: string | undefined;
  required?: boolean;
}) {
  const listId = useId();
  const [open, setOpen] = useState(false);
  const q = useDebounced(value.trim(), 250);
  const res = useQuery({
    queryKey: ['lookup', 'people', q],
    queryFn: () => searchPeople(q),
    enabled: q.length >= 2,
    staleTime: 30_000,
  });
  useEffect(() => {
    if (value.trim().length < 2) setOpen(false);
  }, [value]);
  const items = res.data ?? [];
  return (
    <div className="relative">
      <Fld name={name} label={label} error={error} required={required} hint="Start typing a name">
        {(p) => (
          <Input
            {...p}
            role="combobox"
            aria-expanded={open && items.length > 0}
            aria-controls={listId}
            aria-autocomplete="list"
            autoComplete="off"
            value={value}
            onChange={(e) => {
              onChange(e.target.value);
              onPick(null);
              setOpen(true);
            }}
            onKeyDown={(e) => {
              if (e.key === 'Escape') setOpen(false);
            }}
          />
        )}
      </Fld>
      {open && items.length > 0 ? (
        <ul
          id={listId}
          role="listbox"
          aria-label={`${label} suggestions`}
          className="absolute z-20 mt-1 max-h-56 w-full overflow-auto rounded-ctl border border-line bg-white shadow-pop"
        >
          {items.map((p) => (
            <li key={p.id} role="option" aria-selected={false}>
              <button
                type="button"
                className="block w-full px-3 py-2 text-left text-sm hover:bg-tint"
                onClick={() => {
                  onChange(p.name);
                  onPick(p);
                  setOpen(false);
                }}
              >
                <span className="font-bold">{p.name}</span>
                {p.department ? <span className="ml-2 text-xs text-muted">{p.department}</span> : null}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

/** Free text input with suggestions from a lookup (departments, entities, roles). */
export function LookupDatalist({ id, items }: { id: string; items: Ref[] | undefined }) {
  return (
    <datalist id={id}>
      {(items ?? []).map((i) => (
        <option key={i.id} value={i.name} />
      ))}
    </datalist>
  );
}
