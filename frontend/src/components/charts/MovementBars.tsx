import { C, FONT } from './palette';

/** Hires up (yellow) and exits down (coral) around a zero line. */
export function MovementBars({
  hires,
  exits,
  labels,
  width = 720,
  height = 110,
  label = 'Hires and exits by month',
}: {
  hires: number[];
  exits: number[];
  labels?: string[];
  width?: number;
  height?: number;
  label?: string;
}) {
  const L = 44,
    R = 12;
  const pw = width - L - R;
  const mid = 46;
  const bw = (pw / Math.max(hires.length, 1)) * 0.46;
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      width="100%"
      role="img"
      aria-label={label}
      style={{ display: 'block', height: 'auto', fontFamily: FONT }}
    >
      <title>{label}</title>
      <line x1={L} x2={width - R} y1={mid} y2={mid} stroke="#D5E2F5" />
      <text x={L - 8} y={mid + 4} fontSize="11" fill={C.axis} textAnchor="end">
        0
      </text>
      {hires.map((a, i) => {
        const b = exits[i] ?? 0;
        const cx = L + (pw * (i + 0.5)) / hires.length;
        return (
          <g key={i}>
            <rect x={cx - bw / 2} y={mid - a * 5.5} width={bw} height={a * 5.5} rx={3} fill={C.yellow}>
              <title>{`${labels?.[i] ?? i + 1}: ${a} hires`}</title>
            </rect>
            <rect x={cx - bw / 2} y={mid} width={bw} height={b * 5.5} rx={3} fill={C.coral}>
              <title>{`${labels?.[i] ?? i + 1}: ${b} exits`}</title>
            </rect>
            {labels?.[i] ? (
              <text x={cx} y={height - 4} fontSize="11" fill={C.axis} textAnchor="middle">
                {labels[i]}
              </text>
            ) : null}
          </g>
        );
      })}
    </svg>
  );
}
