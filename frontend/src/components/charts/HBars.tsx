import { C, FONT } from './palette';

export interface HBarRow {
  name: string;
  value: number;
  color?: string;
}

/** A path that does not fit keeps its last levels: "Finance / Accounts / Accounts Payable" -> "… / Accounts Payable". */
export function shortLabel(name: string, max = 22): string {
  if (name.length <= max) return name;
  const parts = name.split(' / ');
  let out = parts.pop() ?? name;
  if (out.length > max) return `${out.slice(0, max - 1)}…`;
  while (parts.length) {
    const next = `${parts[parts.length - 1]} / ${out}`;
    if (next.length + 4 > max) break;
    out = next;
    parts.pop();
  }
  return parts.length ? `… / ${out}` : out;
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
  const L = rows.some((r) => r.name.length > 16) ? 150 : 112;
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
              <title>{r.name}</title>
              {shortLabel(r.name)}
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
