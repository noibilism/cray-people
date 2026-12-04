import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { setupMockApi } from '@/test/msw';
import { buildDepartmentTree } from '@/features/refs/hooks';
import { COUNTRY_LIST } from '@/lib/data/countries';
import { CURRENCY_LIST, SUGGESTED_CURRENCY_CODES } from '@/lib/data/currencies';
import { CountrySelect, CurrencySelect, DepartmentSelect, EntitySelect, GradeSelect } from './index';

const server = setupMockApi();

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}
function Controlled({ children }: { children: (v: string, set: (x: string) => void) => React.ReactNode }) {
  const [v, setV] = useState('');
  return <>{children(v, setV)}</>;
}
const names = () => screen.queryAllByRole('option').map((o) => o.textContent);

describe('reference data', () => {
  it('has the full ISO 3166 and 4217 lists with unique codes', () => {
    expect(COUNTRY_LIST).toHaveLength(249);
    expect(new Set(COUNTRY_LIST.map((c) => c.code)).size).toBe(249);
    expect(COUNTRY_LIST.every((c) => /^[A-Z]{2}$/.test(c.code) && /^[A-Z]{3}$/.test(c.currency))).toBe(true);
    expect(new Set(CURRENCY_LIST.map((c) => c.code)).size).toBe(CURRENCY_LIST.length);
    const codes = new Set(CURRENCY_LIST.map((c) => c.code));
    for (const c of SUGGESTED_CURRENCY_CODES) expect(codes.has(c)).toBe(true);
    for (const c of COUNTRY_LIST) expect(codes.has(c.currency)).toBe(true);
  });
});

describe('CountrySelect and CurrencySelect', () => {
  it('pins Nigeria, Ghana and Kenya and finds countries by name, code or without accents', async () => {
    const user = userEvent.setup();
    wrap(
      <Controlled>{(v, set) => <CountrySelect aria-label="Country" value={v} onChange={set} />}</Controlled>,
    );
    const input = screen.getByRole('combobox', { name: 'Country' });
    await user.click(input);
    await waitFor(() => expect(screen.getAllByRole('option').length).toBeGreaterThan(200));
    expect(names().slice(0, 3)).toEqual(['NigeriaNG', 'GhanaGH', 'KenyaKE']);
    await user.keyboard('cote');
    expect(names()).toEqual(["Côte d'IvoireCI"]);
    await user.keyboard('{Control>}a{/Control}za');
    expect(names()[0]).toBe('South AfricaZA');
    await user.click(screen.getAllByRole('option')[0]!);
    expect(input).toHaveAttribute('data-value', 'ZA');
  });

  it('pins the main currencies and matches by code, name or symbol text', async () => {
    const user = userEvent.setup();
    wrap(
      <Controlled>
        {(v, set) => <CurrencySelect aria-label="Currency" value={v} onChange={set} />}
      </Controlled>,
    );
    const input = screen.getByRole('combobox', { name: 'Currency' });
    await user.click(input);
    await waitFor(() => expect(screen.getAllByRole('option').length).toBeGreaterThan(100));
    expect(
      names()
        .slice(0, 7)
        .map((n) => n?.slice(0, 3)),
    ).toEqual(['NGN', 'GHS', 'KES', 'USD', 'CAD', 'EUR', 'GBP']);
    await user.keyboard('rand');
    expect(names()[0]).toMatch(/^ZAR/);
    await user.keyboard('{Control>}a{/Control}cedi');
    expect(names()[0]).toMatch(/^GHS/);
  });
});

describe('EntitySelect, DepartmentSelect, GradeSelect', () => {
  it('lists entities with currency and country, and supports "All entities"', async () => {
    server.use(
      http.get('*/admin/entities', () =>
        HttpResponse.json({
          data: [
            { id: 'e1', name: 'Bloc MFB', code: 'BLOC', currency: 'NGN', country: 'NG' },
            { id: 'e2', name: 'UVA Global', code: 'UVA', currency: 'CAD', country: 'CA' },
          ],
          page: {},
        }),
      ),
    );
    const user = userEvent.setup();
    wrap(
      <Controlled>
        {(v, set) => <EntitySelect aria-label="Entity" emptyLabel="All entities" value={v} onChange={set} />}
      </Controlled>,
    );
    const input = screen.getByRole('combobox', { name: 'Entity' });
    expect(input).toHaveValue('All entities');
    await user.click(input);
    await waitFor(() => expect(names()).toEqual(['All entities', 'Bloc MFBNGN · NG', 'UVA GlobalCAD · CA']));
    await user.keyboard('{Control>}a{/Control}cad');
    expect(names()).toEqual(['UVA GlobalCAD · CA']);
    await user.click(screen.getByRole('option'));
    expect(input).toHaveAttribute('data-value', 'e2');
  });

  it('builds department paths from parent_id, tolerates a missing parent_id and cycles', () => {
    const tree = buildDepartmentTree([
      { id: 'b', name: 'Settlements', parent_id: 'a' },
      { id: 'a', name: 'Finance' },
      { id: 'c', name: 'Legal' },
      { id: 'x', name: 'X', parent_id: 'y' },
      { id: 'y', name: 'Y', parent_id: 'x' },
    ]);
    expect(tree.map((d) => d.path)).toEqual(['Finance', 'Finance / Settlements', 'Legal', 'X / Y', 'Y / X']);
    expect(buildDepartmentTree([{ id: 'q', name: 'Q', path: 'Ops / Q', depth: 2 }])[0]).toMatchObject({
      path: 'Ops / Q',
      depth: 2,
    });
  });

  it('shows the department path, matches any part of it and keeps parents selectable', async () => {
    server.use(
      http.get('*/admin/departments', () =>
        HttpResponse.json({
          data: [
            { id: 'd1', name: 'Finance', code: 'FIN' },
            { id: 'd2', name: 'Settlements', code: 'SET', parent_id: 'd1' },
            { id: 'd3', name: 'Engineering', code: 'ENG' },
          ],
          page: {},
        }),
      ),
    );
    const user = userEvent.setup();
    wrap(
      <Controlled>
        {(v, set) => (
          <DepartmentSelect aria-label="Department" emptyLabel="All departments" value={v} onChange={set} />
        )}
      </Controlled>,
    );
    const input = screen.getByRole('combobox', { name: 'Department' });
    await user.click(input);
    await waitFor(() => expect(names()).toHaveLength(4));
    expect(
      names()
        .slice(1)
        .map((n) => n?.replace(/[A-Z]{3}$/, '')),
    ).toEqual(['Engineering', 'Finance', 'Finance / Settlements']);
    await user.keyboard('financ');
    expect(names().map((n) => n?.replace(/[A-Z]{3}$/, ''))).toEqual(['Finance', 'Finance / Settlements']);
    await user.click(screen.getAllByRole('option')[0]!);
    expect(input).toHaveAttribute('data-value', 'd1');
  });

  it('reads every page, hides excluded ids, disables inactive departments and can store the code', async () => {
    const rows = Array.from({ length: 130 }, (_, i) => ({
      id: `d${i}`,
      name: `Dept ${String(i).padStart(3, '0')}`,
      code: `C${i}`,
      path: `Dept ${String(i).padStart(3, '0')}`,
      depth: 1,
      active: i !== 5,
    }));
    server.use(
      http.get('*/admin/departments', ({ request }) => {
        const u = new URL(request.url).searchParams;
        const limit = Number(u.get('limit'));
        const page = Number(u.get('page') ?? 1);
        return HttpResponse.json({ data: rows.slice((page - 1) * limit, page * limit), page: { total: rows.length } });
      }),
    );
    const user = userEvent.setup();
    wrap(
      <Controlled>
        {(v, set) => (
          <DepartmentSelect aria-label="Department" valueKey="code" excludeIds={['d1']} value={v} onChange={set} />
        )}
      </Controlled>,
    );
    const input = screen.getByRole('combobox', { name: 'Department' });
    await user.click(input);
    await user.keyboard('Dept 12');
    // Dept 120 to 129 exist only on page 2.
    await waitFor(() => expect(names().length).toBeGreaterThanOrEqual(10));
    await user.keyboard('{Control>}a{/Control}Dept 005');
    const inactive = screen.getAllByRole('option')[0]!;
    expect(inactive).toHaveAttribute('aria-disabled', 'true');
    await user.keyboard('{Control>}a{/Control}Dept 001');
    expect(screen.queryAllByRole('option')).toHaveLength(0);
    await user.keyboard('{Control>}a{/Control}Dept 002');
    await user.click(screen.getAllByRole('option')[0]!);
    expect(input).toHaveAttribute('data-value', 'C2');
  });

  it('orders grades by level and shows the level', async () => {
    server.use(
      http.get('*/admin/grades', () =>
        HttpResponse.json({
          data: [
            { id: 'g3', name: 'Senior', code: 'G3', level: 3 },
            { id: 'g1', name: 'Junior', code: 'G1', level: 1 },
            { id: 'g2', name: 'Associate', code: 'G2', level: 2 },
          ],
          page: {},
        }),
      ),
    );
    const user = userEvent.setup();
    wrap(<Controlled>{(v, set) => <GradeSelect aria-label="Grade" value={v} onChange={set} />}</Controlled>);
    await user.click(screen.getByRole('combobox', { name: 'Grade' }));
    await waitFor(() => expect(names()).toEqual(['JuniorLevel 1', 'AssociateLevel 2', 'SeniorLevel 3']));
    await user.keyboard('level 3');
    expect(names()).toEqual(['SeniorLevel 3']);
  });
});
