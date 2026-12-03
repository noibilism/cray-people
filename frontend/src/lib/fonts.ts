import localFont from 'next/font/local';

export const manrope = localFont({
  src: '../fonts/Manrope-latin.woff2',
  weight: '200 800',
  display: 'swap',
  variable: '--font-manrope',
  fallback: ['Arial', 'sans-serif'],
});
