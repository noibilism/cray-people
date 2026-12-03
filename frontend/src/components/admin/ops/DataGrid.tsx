'use client';

import type { KeyboardEvent, ReactNode } from 'react';
import { Table, TBody, Td, Th, THead, Tr } from '@/components/ui';

export interface GridColumn<T> {
  key: string;
  header: ReactNode;
  cell: (row: T) => ReactNode;
  align?: 'left' | 'right' | 'center';
  className?: string;
}

/**
 * Table with test ids: wrapper `list-<name>`, rows `row-<name>`, cells `cell-<name>-<col>`.
 * Clickable rows are keyboard operable (Enter or Space) and nested buttons do not trigger the row.
 */
export function DataGrid<T>({
  name,
  columns,
  rows,
  rowKey,
  caption,
  minWidth = 640,
  onRowClick,
  rowLabel,
  selectedKey,
}: {
  name: string;
  columns: GridColumn<T>[];
  rows: T[];
  rowKey: (r: T) => string;
  caption: string;
  minWidth?: number;
  onRowClick?: (r: T) => void;
  rowLabel?: (r: T) => string;
  selectedKey?: string | null;
}) {
  function onKey(e: KeyboardEvent, r: T) {
    if (e.target !== e.currentTarget) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onRowClick?.(r);
    }
  }
  return (
    <div data-testid={`list-${name}`}>
      <Table caption={caption} minWidth={minWidth}>
        <THead>
          <tr>
            {columns.map((c) => (
              <Th key={c.key} align={c.align} className={c.className}>
                {c.header}
              </Th>
            ))}
          </tr>
        </THead>
        <TBody>
          {rows.map((r) => {
            const k = rowKey(r);
            return (
              <Tr
                key={k}
                data-testid={`row-${name}`}
                interactive={Boolean(onRowClick)}
                tabIndex={onRowClick ? 0 : undefined}
                aria-label={onRowClick ? rowLabel?.(r) : undefined}
                aria-selected={onRowClick && selectedKey !== undefined ? selectedKey === k : undefined}
                className={selectedKey === k ? 'bg-tint' : undefined}
                onClick={
                  onRowClick
                    ? (e) => {
                        if ((e.target as HTMLElement).closest('button,a,input,select,label')) return;
                        onRowClick(r);
                      }
                    : undefined
                }
                onKeyDown={onRowClick ? (e) => onKey(e, r) : undefined}
              >
                {columns.map((c) => (
                  <Td
                    key={c.key}
                    align={c.align}
                    className={c.className}
                    data-testid={`cell-${name}-${c.key}`}
                  >
                    {c.cell(r)}
                  </Td>
                ))}
              </Tr>
            );
          })}
        </TBody>
      </Table>
    </div>
  );
}
