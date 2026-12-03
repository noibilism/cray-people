import { C, FONT } from './palette';

export interface HBarRow {
  name: string;
  value: number;
  color?: string;
}

export function HBars({
  rows,
  target,
  width = 420,
  unit = '%',
  max = 30,
  label = 'Bar chart',
}: {
  rows: HBarRow[];
  target?: number;
  width?: number;
  unit?: string;
  max?: number;
  label?: string;
}) {
  const rh = 38;
  const L = 112;
  const pw = width - L - 40;
  const h = rows.length * rh + 22;
  const tx = target !== undefined ? L + (pw * target) / max : 0;
  return (
    <svg
      viewBox={`0 0 ${width} ${h}`}
      width="100%"
      role="img"
      aria-label={label}
      style={{ display: 'block', height: 'auto', fontFamily: FONT }}
    >
      <title>{label}</title>
      {rows.map((r, i) => {
        const yy = i * rh + 8;
        return (
          <g key={r.name}>
            <text x="0" y={yy + 15} fontSize="12.5" fontWeight={600} fill={C.navy}>
              {r.name}
            </text>
            <rect x={L} y={yy + 3} width={pw} height="14" rx="7" fill={C.grid} />
            <rect
              x={L}
              y={yy + 3}
              width={Math.max(0, Math.min(pw, (pw * r.value) / max))}
              height="14"
              rx="7"
              fill={r.color ?? C.royal}
            />
            <text x={width} y={yy + 15} fontSize="12.5" fontWeight={800} fill={C.navy} textAnchor="end">
              {r.value}
              {unit}
            </text>
          </g>
        );
      })}
      {target !== undefined ? (
        <g>
          <line
            x1={tx}
            x2={tx}
            y1="0"
            y2={rows.length * rh}
            stroke={C.navy}
            strokeWidth="1.5"
            strokeDasharray="4 3"
          />
          <text x={tx} y={rows.length * rh + 14} fontSize="11" fill={C.muted} textAnchor="middle">
            target {target}
            {unit}
          </text>
        </g>
      ) : null}
    </svg>
  );
}
