import { C, FONT } from './palette';

export interface FunnelStage {
  name: string;
  value: number;
  color: string;
}

export function Funnel({
  stages,
  width = 420,
  label = 'Funnel chart',
}: {
  stages: FunnelStage[];
  width?: number;
  label?: string;
}) {
  const first = stages[0]?.value ?? 1;
  const rh = 46;
  return (
    <svg
      viewBox={`0 0 ${width} ${stages.length * rh}`}
      width="100%"
      role="img"
      aria-label={label}
      style={{ display: 'block', height: 'auto', fontFamily: FONT }}
    >
      <title>{label}</title>
      {stages.map((s, i) => {
        const bw = Math.max(((width - 150) * s.value) / (first || 1), 40);
        const yy = i * rh;
        const prev = stages[i - 1]?.value;
        return (
          <g key={s.name}>
            <rect x="0" y={yy} width={bw} height="36" rx="8" fill={s.color} />
            <text
              x="12"
              y={yy + 23}
              fontSize="13"
              fontWeight={800}
              fill={s.color === C.navy || s.color === C.royal ? '#FFFFFF' : C.navy}
            >
              {s.value}
            </text>
            <text x={bw + 12} y={yy + 23} fontSize="12.5" fontWeight={600} fill={C.navy}>
              {s.name}
            </text>
            {prev ? (
              <text x={width} y={yy + 23} fontSize="12" fill={C.muted} textAnchor="end">
                {Math.round((s.value / prev) * 100)}%
              </text>
            ) : null}
          </g>
        );
      })}
    </svg>
  );
}
