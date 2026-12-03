import { useId } from 'react';
import { C, FONT } from './palette';

export function AreaChart({
  values,
  labels,
  width = 720,
  height = 250,
  lo,
  hi,
  color = C.royal,
  format = (v: number) => String(v),
  label = 'Area chart',
}: {
  values: number[];
  labels: string[];
  width?: number;
  height?: number;
  lo?: number;
  hi?: number;
  color?: string;
  format?: (v: number) => string;
  label?: string;
}) {
  const gid = useId();
  if (values.length < 2) return null;
  const L = 44,
    R = 12,
    T = 12,
    B = 28;
  const min = lo ?? Math.min(...values) - 8;
  const max = hi ?? Math.max(...values) + 4;
  const pw = width - L - R;
  const ph = height - T - B;
  const x = (i: number) => L + (pw * i) / (values.length - 1);
  const y = (v: number) => T + ph * (1 - (v - min) / (max - min || 1));
  const pts = values.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(' ');
  const last = values[values.length - 1] as number;
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      width="100%"
      role="img"
      aria-label={label}
      style={{ display: 'block', height: 'auto', fontFamily: FONT }}
    >
      <title>{label}</title>
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={color} stopOpacity=".22" />
          <stop offset="1" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      {[0, 1, 2, 3, 4].map((k) => {
        const v = min + ((max - min) * k) / 4;
        return (
          <g key={k}>
            <line x1={L} x2={width - R} y1={y(v)} y2={y(v)} stroke={C.grid} />
            <text x={L - 8} y={y(v) + 4} fontSize="11" fill={C.axis} textAnchor="end">
              {format(Math.round(v))}
            </text>
          </g>
        );
      })}
      <polygon points={`${L},${T + ph} ${pts} ${width - R},${T + ph}`} fill={`url(#${gid})`} />
      <polyline
        points={pts}
        fill="none"
        stroke={color}
        strokeWidth={3}
        strokeLinejoin="round"
        strokeLinecap="round"
      />
      <circle cx={x(values.length - 1)} cy={y(last)} r={5} fill="#fff" stroke={color} strokeWidth={3} />
      <text
        x={x(values.length - 1) - 8}
        y={y(last) - 12}
        fontSize="12"
        fontWeight={800}
        fill={C.navy}
        textAnchor="end"
      >
        {format(last)}
      </text>
      {labels.map((l, i) => (
        <text key={`${l}-${i}`} x={x(i)} y={height - 8} fontSize="11" fill={C.axis} textAnchor="middle">
          {l}
        </text>
      ))}
    </svg>
  );
}
