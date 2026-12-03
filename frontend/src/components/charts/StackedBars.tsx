import { C, FONT } from './palette';

export function StackedBars({
  data,
  labels,
  colors,
  width = 560,
  height = 250,
  label = 'Stacked bar chart',
  format = (v: number) => v.toFixed(0),
}: {
  /** data[i][j] = value of series j in bar i */
  data: number[][];
  labels: string[];
  colors: string[];
  width?: number;
  height?: number;
  label?: string;
  format?: (v: number) => string;
}) {
  const L = 40,
    R = 8,
    T = 10,
    B = 28;
  const pw = width - L - R;
  const ph = height - T - B;
  const mx = Math.max(1, ...data.map((c) => c.reduce((a, b) => a + b, 0))) * 1.12;
  const bw = (pw / Math.max(data.length, 1)) * 0.62;
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      width="100%"
      role="img"
      aria-label={label}
      style={{ display: 'block', height: 'auto', fontFamily: FONT }}
    >
      <title>{label}</title>
      {[0, 1, 2, 3, 4].map((k) => {
        const yy = T + ph * (1 - k / 4);
        return (
          <g key={k}>
            <line x1={L} x2={width - R} y1={yy} y2={yy} stroke={C.grid} />
            <text x={L - 6} y={yy + 4} fontSize="11" fill={C.axis} textAnchor="end">
              {format((mx * k) / 4)}
            </text>
          </g>
        );
      })}
      {data.map((col, i) => {
        const cx = L + (pw * (i + 0.5)) / data.length;
        let base = T + ph;
        return (
          <g key={i}>
            {col.map((v, j) => {
              const hh = (ph * v) / mx;
              base -= hh;
              return (
                <rect
                  key={j}
                  x={cx - bw / 2}
                  y={base}
                  width={bw}
                  height={Math.max(hh - 1, 0)}
                  fill={colors[j] ?? C.sky}
                >
                  <title>{`${labels[i]}: ${format(v)}`}</title>
                </rect>
              );
            })}
            <text x={cx} y={height - 8} fontSize="11" fill={C.axis} textAnchor="middle">
              {labels[i]}
            </text>
          </g>
        );
      })}
    </svg>
  );
}
