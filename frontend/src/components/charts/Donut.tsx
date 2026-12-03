import { C, FONT } from './palette';

export function Donut({
  parts,
  colors,
  center,
  sub,
  size = 200,
  label = 'Donut chart',
  names,
}: {
  parts: number[];
  colors: string[];
  center: string;
  sub?: string;
  size?: number;
  label?: string;
  names?: string[];
}) {
  const total = parts.reduce((a, b) => a + b, 0) || 1;
  const r = 70;
  const c = 2 * Math.PI * r;
  let off = 0;
  return (
    <svg
      viewBox="0 0 200 200"
      width={size}
      height={size}
      role="img"
      aria-label={label}
      style={{ fontFamily: FONT }}
    >
      <title>{label}</title>
      <circle cx="100" cy="100" r={r} fill="none" stroke={C.grid} strokeWidth="26" />
      {parts.map((p, i) => {
        const d = (c * p) / total;
        const el = (
          <circle
            key={i}
            cx="100"
            cy="100"
            r={r}
            fill="none"
            stroke={colors[i] ?? C.sky}
            strokeWidth="26"
            strokeDasharray={`${Math.max(d - 2, 0).toFixed(1)} ${(c - d + 2).toFixed(1)}`}
            strokeDashoffset={(-off).toFixed(1)}
            transform="rotate(-90 100 100)"
          >
            <title>{`${names?.[i] ?? `Part ${i + 1}`}: ${p}`}</title>
          </circle>
        );
        off += d;
        return el;
      })}
      <text x="100" y="102" fontSize="30" fontWeight={800} fill={C.navy} textAnchor="middle">
        {center}
      </text>
      {sub ? (
        <text x="100" y="122" fontSize="12" fill={C.axis} textAnchor="middle">
          {sub}
        </text>
      ) : null}
    </svg>
  );
}
