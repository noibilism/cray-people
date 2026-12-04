import { C } from './palette';

function shade(v: number): { bg: string; fg: string } {
  if (v < 50) return { bg: C.tint, fg: C.navy };
  if (v < 70) return { bg: C.sky, fg: C.navy };
  if (v < 85) return { bg: C.mid, fg: '#0B2E66' };
  return { bg: C.royal, fg: '#FFFFFF' };
}

export function Heatmap({
  rows,
  cols,
  values,
  label = 'Heatmap',
}: {
  rows: string[];
  cols: string[];
  values: number[][];
  label?: string;
}) {
  return (
    <div
      role="table"
      aria-label={label}
      className="grid items-center gap-1"
      style={{ gridTemplateColumns: `120px repeat(${cols.length}, minmax(0, 1fr))` }}
    >
      <div role="row" className="contents">
        <div role="columnheader" />
        {cols.map((c) => (
          <div key={c} role="columnheader" className="text-center text-[11px] font-bold text-muted">
            {c}
          </div>
        ))}
      </div>
      {rows.map((r, ri) => (
        <div key={r} role="row" className="contents">
          <div role="rowheader" title={r} className="break-words text-[13px] font-bold">
            {r}
          </div>
          {cols.map((c, ci) => {
            const v = values[ri]?.[ci] ?? 0;
            const s = shade(v);
            return (
              <div
                key={c}
                role="cell"
                aria-label={`${r}, ${c}: ${v}%`}
                className="flex h-[34px] items-center justify-center rounded-lg text-xs font-extrabold"
                style={{ background: s.bg, color: s.fg }}
              >
                {v}%
              </div>
            );
          })}
        </div>
      ))}
    </div>
  );
}
