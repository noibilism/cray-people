'use client';

import { useMemo } from 'react';
import {
  SearchableSelect,
  type SearchableOption,
  type SearchableSelectProps,
} from '@/components/ui/SearchableSelect';
import {
  useCountries,
  useCurrencies,
  useDepartmentNodes,
  useEntityOptions,
  useGradeOptions,
} from '@/features/refs/hooks';
import { SUGGESTED_COUNTRY_CODES } from '@/lib/data/countries-meta';
import { SUGGESTED_CURRENCY_CODES } from '@/lib/data/currencies-meta';

type Base = Omit<SearchableSelectProps, 'options' | 'loading'>;

/** Country picker. Value is the ISO 3166 alpha-2 code ("NG"). African markets are pinned first. */
export function CountrySelect({ suggested = SUGGESTED_COUNTRY_CODES, ...rest }: Base) {
  const list = useCountries();
  const options = useMemo<SearchableOption[]>(
    () => (list ?? []).map((c) => ({ value: c.code, label: c.name, hint: c.code })),
    [list],
  );
  return (
    <SearchableSelect
      placeholder="Select a country"
      groupLabel="All countries"
      noResultsLabel="No matching country"
      suggested={suggested}
      {...rest}
      options={options}
      loading={!list}
    />
  );
}

/** Currency picker. Value is the ISO 4217 code ("NGN"). */
export function CurrencySelect({ suggested = SUGGESTED_CURRENCY_CODES, ...rest }: Base) {
  const list = useCurrencies();
  const options = useMemo<SearchableOption[]>(
    () =>
      (list ?? []).map((c) => ({
        value: c.code,
        label: `${c.code} - ${c.name}`,
        hint: c.symbol,
        keywords: [c.name],
      })),
    [list],
  );
  return (
    <SearchableSelect
      placeholder="Select a currency"
      groupLabel="All currencies"
      noResultsLabel="No matching currency"
      suggested={suggested}
      {...rest}
      options={options}
      loading={!list}
    />
  );
}

export type EntityValueKey = 'id' | 'name' | 'code';

/**
 * Entity (legal entity) picker fed by the tenant's `/admin/entities`.
 * `valueKey` picks what is stored: the id (default) or the name for fields that hold free text.
 * Use `emptyLabel="All entities"` for filters.
 */
export function EntitySelect({ valueKey = 'id', ...rest }: Base & { valueKey?: EntityValueKey }) {
  const q = useEntityOptions();
  const options = useMemo<SearchableOption[]>(
    () =>
      (q.data ?? []).map((e) => ({
        value: e[valueKey] ?? e.id,
        label: e.name,
        hint: [e.currency, e.country].filter(Boolean).join(' · ') || undefined,
        keywords: [e.code ?? '', e.country ?? '', e.currency ?? ''].filter(Boolean),
      })),
    [q.data, valueKey],
  );
  return (
    <SearchableSelect
      placeholder="Select an entity"
      noResultsLabel="No matching entity"
      {...rest}
      options={options}
      loading={q.isLoading}
    />
  );
}

export type DepartmentValueKey = 'id' | 'name' | 'code';

/**
 * Department picker showing the path ("Finance / Settlements"), searchable by any part of it, code or name.
 * Parent departments are selectable. Filtering by a department includes its descendants on the server
 * (`include_descendants` defaults to true), so a filter needs only `emptyLabel="All departments"`.
 * `valueKey` is what is stored: the id (default), the code (unique, for fields that hold free text such as access pack
 * rules) or the name. `excludeIds` hides departments (a node and its descendants in a parent picker). Inactive
 * departments cannot be chosen, except when one is already the value. A value that matches no department
 * (an old free text name) is kept visible so it is not silently dropped.
 */
export function DepartmentSelect({
  valueKey = 'id',
  excludeIds,
  ...rest
}: Base & { valueKey?: DepartmentValueKey; excludeIds?: ReadonlySet<string> | readonly string[] | undefined }) {
  const q = useDepartmentNodes();
  const options = useMemo<SearchableOption[]>(() => {
    const skip = excludeIds instanceof Set ? excludeIds : new Set(excludeIds ?? []);
    const seen = new Set<string>();
    const out: SearchableOption[] = [];
    for (const d of q.data ?? []) {
      if (skip.has(d.id)) continue;
      const value = valueKey === 'name' ? d.name : valueKey === 'code' ? d.code ?? d.name : d.id;
      if (seen.has(value)) continue;
      seen.add(value);
      out.push({
        value,
        label: d.active ? d.path : `${d.path} (inactive)`,
        hint: d.code,
        keywords: d.code ? [d.code, d.name] : [d.name],
        disabled: !d.active && rest.value !== value,
      });
    }
    if (valueKey !== 'id' && rest.value && q.data && !seen.has(rest.value)) out.unshift({ value: rest.value, label: rest.value });
    return out;
  }, [q.data, valueKey, excludeIds, rest.value]);
  return (
    <SearchableSelect
      placeholder="Select a department"
      noResultsLabel="No matching department"
      {...rest}
      options={options}
      loading={q.isLoading}
    />
  );
}

/** Grade picker: name with the level when there is one, ordered by level. */
export function GradeSelect({ valueKey = 'id', ...rest }: Base & { valueKey?: 'id' | 'name' | 'code' }) {
  const q = useGradeOptions();
  const options = useMemo<SearchableOption[]>(
    () =>
      (q.data ?? []).map((g) => ({
        value: g[valueKey] ?? g.id,
        label: g.name,
        hint: g.level ? `Level ${g.level}` : g.code,
        keywords: [g.code ?? '', g.level ? `level ${g.level}` : ''].filter(Boolean),
      })),
    [q.data, valueKey],
  );
  return (
    <SearchableSelect
      placeholder="Select a grade"
      noResultsLabel="No matching grade"
      {...rest}
      options={options}
      loading={q.isLoading}
    />
  );
}
