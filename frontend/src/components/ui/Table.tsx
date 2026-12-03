import type { HTMLAttributes, ReactNode, TdHTMLAttributes, ThHTMLAttributes } from 'react';
import { cn } from '@/lib/cn';

/** Bordered, rounded, horizontally scrollable table with a sticky header. */
export function Table({
  children,
  caption,
  minWidth = 640,
  maxHeight,
  className,
  'data-testid': testId,
}: {
  children: ReactNode;
  caption?: string;
  minWidth?: number;
  maxHeight?: number | string;
  className?: string;
  /** `list-<name>` (qa/TESTIDS.md) */
  'data-testid'?: string;
}) {
  return (
    <div
      data-testid={testId}
      className={cn('overflow-auto rounded-xl border border-line bg-white', className)}
      style={{ maxHeight }}
      tabIndex={0}
      role="region"
      aria-label={caption ?? 'Table'}
    >
      <table className="w-full border-collapse text-sm text-navy" style={{ minWidth }}>
        {caption ? <caption className="sr-only">{caption}</caption> : null}
        {children}
      </table>
    </div>
  );
}

export const THead = ({ children }: { children: ReactNode }) => <thead>{children}</thead>;
export const TBody = ({ children }: { children: ReactNode }) => <tbody>{children}</tbody>;

export function Tr({
  className,
  interactive,
  ...rest
}: HTMLAttributes<HTMLTableRowElement> & { interactive?: boolean }) {
  return (
    <tr
      className={cn(interactive && 'cursor-pointer hover:bg-page', 'focus-within:bg-page', className)}
      {...rest}
    />
  );
}

export function Th({
  align = 'left',
  className,
  children,
  ...rest
}: ThHTMLAttributes<HTMLTableCellElement> & { align?: 'left' | 'right' | 'center' }) {
  return (
    <th
      scope="col"
      className={cn(
        'sticky top-0 z-[1] whitespace-nowrap border-b border-line bg-page px-4 py-2.5 text-xs font-bold text-muted',
        align === 'right' ? 'text-right' : align === 'center' ? 'text-center' : 'text-left',
        className,
      )}
      {...rest}
    >
      {children}
    </th>
  );
}

export function Td({
  align = 'left',
  className,
  ...rest
}: TdHTMLAttributes<HTMLTableCellElement> & { align?: 'left' | 'right' | 'center' }) {
  return (
    <td
      className={cn(
        'border-b border-soft px-4 py-3 align-middle',
        align === 'right' ? 'text-right tabular-nums' : align === 'center' ? 'text-center' : 'text-left',
        className,
      )}
      {...rest}
    />
  );
}

export interface Column<T> {
  key: string;
  header: ReactNode;
  cell: (row: T) => ReactNode;
  align?: 'left' | 'right' | 'center';
  className?: string;
}

/** Declarative convenience wrapper. */
export function DataTable<T>({
  columns,
  rows,
  rowKey,
  caption,
  minWidth,
  empty,
  onRowClick,
  maxHeight,
}: {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  caption?: string;
  minWidth?: number;
  empty?: ReactNode;
  onRowClick?: (row: T) => void;
  maxHeight?: number | string;
}) {
  return (
    <Table caption={caption} minWidth={minWidth} maxHeight={maxHeight}>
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
        {rows.length === 0 ? (
          <tr>
            <td colSpan={columns.length} className="px-4 py-10 text-center text-muted">
              {empty ?? 'Nothing to show.'}
            </td>
          </tr>
        ) : (
          rows.map((r) => (
            <Tr
              key={rowKey(r)}
              interactive={Boolean(onRowClick)}
              onClick={onRowClick ? () => onRowClick(r) : undefined}
            >
              {columns.map((c) => (
                <Td key={c.key} align={c.align} className={c.className}>
                  {c.cell(r)}
                </Td>
              ))}
            </Tr>
          ))
        )}
      </TBody>
    </Table>
  );
}
