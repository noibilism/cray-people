import type { Config } from 'tailwindcss';

const config: Config = {
  content: ['./src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        navy: '#0B2E66',
        royal: '#1E498F',
        yellow: '#F6CD58',
        coral: '#F76C6C',
        sky: '#B4CDED',
        tint: '#E8F0FB',
        cream: '#FFF6DC',
        page: '#F6F8FC',
        line: '#E3EAF6',
        muted: '#4F6A94',
        faint: '#5A7299',
        soft: '#EEF2F8',
        good: { DEFAULT: '#14573A', bg: '#E3F6EB', dot: '#2FA36B' },
        warn: { DEFAULT: '#7A5A00', bg: '#FFF6DC', dot: '#E2B53D' },
        bad: { DEFAULT: '#9B1C1C', bg: '#FDECEC', dot: '#F76C6C' },
        platform: '#071B3F',
      },
      fontFamily: { sans: ['var(--font-manrope)', 'Manrope', 'Arial', 'sans-serif'] },
      borderRadius: { card: '16px', ctl: '10px' },
      boxShadow: {
        card: '0 1px 2px rgba(11,46,102,.04), 0 1px 3px rgba(11,46,102,.04)',
        pop: '0 12px 32px rgba(11,46,102,.18)',
      },
      keyframes: {
        'fade-in': { from: { opacity: '0' }, to: { opacity: '1' } },
        'slide-up': {
          from: { transform: 'translateY(8px)', opacity: '0' },
          to: { transform: 'none', opacity: '1' },
        },
        'slide-left': {
          from: { transform: 'translateX(24px)', opacity: '0' },
          to: { transform: 'none', opacity: '1' },
        },
        shimmer: { '100%': { transform: 'translateX(100%)' } },
      },
      animation: {
        'fade-in': 'fade-in .15s ease-out',
        'slide-up': 'slide-up .18s ease-out',
        'slide-left': 'slide-left .2s ease-out',
      },
    },
  },
  plugins: [],
};
export default config;
