import type { SVGProps } from 'react';

export const ICONS = {
  home: 'M3 11l9-8 9 8M5 10v10h5v-6h4v6h5V10',
  user: 'M12 12a4 4 0 100-8 4 4 0 000 8zM4 21a8 8 0 0116 0',
  cal: 'M4 6h16v14H4zM4 10h16M8 3v4M16 3v4',
  slip: 'M5 3h14v18l-3-2-2 2-2-2-2 2-2-2-3 2zM9 8h6M9 12h6',
  heart: 'M12 21s-8-5-8-11a4.5 4.5 0 018-2.7A4.5 4.5 0 0120 10c0 6-8 11-8 11z',
  card: 'M3 6h18v12H3zM3 10h18',
  book: 'M4 5a2 2 0 012-2h13v16H6a2 2 0 00-2 2zM4 21h15',
  laptop: 'M5 5h14v10H5zM2 19h20',
  grid: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
  people: 'M9 11a3.5 3.5 0 100-7 3.5 3.5 0 000 7zM2 20a7 7 0 0114 0M17 11a3 3 0 100-6M18 20h4a6 6 0 00-4-5.5',
  case: 'M4 8h16v12H4zM9 8V5h6v3M4 13h16',
  money: 'M3 7h18v10H3zM12 9.5a2.5 2.5 0 110 5 2.5 2.5 0 010-5zM6 10v4M18 10v4',
  lib: 'M3 6l9-3 9 3-9 3zM6 10v5c0 1.5 3 3 6 3s6-1.5 6-3v-5',
  pulse: 'M4 12h4l3-7 4 14 3-7h2',
  chart: 'M5 20V10M12 20V4M19 20v-7',
  doc: 'M5 3h14v18H5zM9 8h6M9 12h6M9 16h3',
  check: 'M5 12l4 4 10-10',
  plus: 'M12 5v14M5 12h14',
  search: 'M11 18a7 7 0 110-14 7 7 0 010 14zM21 21l-5-5',
  bell: 'M6 17h12l-1.5-2V11a4.5 4.5 0 00-9 0v4zM10 20h4',
  upload: 'M12 16V4M7 9l5-5 5 5M4 20h16',
  play: 'M8 5l11 7-11 7z',
  lock: 'M6 11h12v9H6zM8 11V8a4 4 0 018 0v3',
  shield: 'M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z',
  alert: 'M12 4l9 16H3zM12 10v4M12 17v.5',
  camera: 'M4 8h4l2-3h4l2 3h4v11H4zM12 17a3.5 3.5 0 100-7 3.5 3.5 0 000 7z',
  phone: 'M8 3h8v18H8zM11 18h2',
  pin: 'M12 21s-7-6-7-11a7 7 0 0114 0c0 5-7 11-7 11zM12 12a2 2 0 100-4 2 2 0 000 4z',
  clock: 'M12 21a9 9 0 100-18 9 9 0 000 18zM12 7v5l3 2',
  dl: 'M12 4v12M7 11l5 5 5-5M4 20h16',
  filter: 'M3 5h18l-7 8v6l-4-2v-4z',
  star: 'M12 3l2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z',
  flag: 'M5 21V4M5 4h12l-2 4 2 4H5',
  link: 'M10 14a4 4 0 005.7 0l3-3a4 4 0 00-5.7-5.7l-1 1M14 10a4 4 0 00-5.7 0l-3 3a4 4 0 005.7 5.7l1-1',
  video: 'M3 6h13v12H3zM16 10l5-3v10l-5-3z',
  x: 'M6 6l12 12M18 6L6 18',
  menu: 'M4 7h16M4 12h16M4 17h16',
  chevronDown: 'M6 9l6 6 6-6',
  chevronUp: 'M6 15l6-6 6 6',
  chevronRight: 'M9 6l6 6-6 6',
  chevronLeft: 'M15 6l-6 6 6 6',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  logout: 'M9 4H4v16h5M16 8l4 4-4 4M20 12H9',
  settings:
    'M12 15a3 3 0 100-6 3 3 0 000 6zM19 12a7 7 0 00-.1-1.2l2-1.5-2-3.4-2.3.9a7 7 0 00-2-1.2L14.2 3h-4l-.4 2.6a7 7 0 00-2 1.2l-2.3-.9-2 3.4 2 1.5a7 7 0 000 2.4l-2 1.5 2 3.4 2.3-.9a7 7 0 002 1.2l.4 2.6h4l.4-2.6a7 7 0 002-1.2l2.3.9 2-3.4-2-1.5c.1-.4.1-.8.1-1.2z',
  building: 'M5 21V4h9v17M14 9h5v12M8 8h3M8 12h3M8 16h3M3 21h18',
  eye: 'M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12zM12 15a3 3 0 100-6 3 3 0 000 6z',
  trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6',
  edit: 'M4 20h4L19 9l-4-4L4 16zM13 7l4 4',
  external: 'M14 4h6v6M20 4l-9 9M18 14v6H4V6h6',
  info: 'M12 21a9 9 0 100-18 9 9 0 000 18zM12 11v5M12 8v.5',
  arrowUp: 'M12 19V5M6 11l6-6 6 6',
  arrowDown: 'M12 5v14M6 13l6 6 6-6',
  mail: 'M3 6h18v12H3zM3 7l9 7 9-7',
  server: 'M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01',
  copy: 'M9 9h11v11H9zM5 15V4h11',
  globe: 'M12 21a9 9 0 100-18 9 9 0 000 18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18',
  refresh: 'M20 11a8 8 0 00-14-4L4 9M4 4v5h5M4 13a8 8 0 0014 4l2-2M20 20v-5h-5',
  pause: 'M8 5v14M16 5v14',
  ban: 'M12 21a9 9 0 100-18 9 9 0 000 18zM5.6 5.6l12.8 12.8',
  wifiOff: 'M3 3l18 18M8.5 16.5a5 5 0 017 0M2 9a15 15 0 016-3.5M22 9a15 15 0 00-8-3.9M12 20h.01',
} as const;

export type IconName = keyof typeof ICONS;

export interface IconProps extends Omit<SVGProps<SVGSVGElement>, 'name'> {
  name: IconName;
  size?: number;
  strokeWidth?: number;
  /** Provide for icon-only meaning; otherwise the icon is decorative */
  label?: string;
}

export function Icon({ name, size = 18, strokeWidth = 1.9, label, ...rest }: IconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      focusable="false"
      {...rest}
    >
      <path d={ICONS[name]} />
    </svg>
  );
}
