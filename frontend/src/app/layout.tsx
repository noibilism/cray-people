import type { Metadata, Viewport } from 'next';
import { headers } from 'next/headers';
import type { ReactNode } from 'react';
import { MockProvider } from '@/components/providers/MockProvider';
import { QueryProvider } from '@/components/providers/QueryProvider';
import { ServiceWorkerRegistration } from '@/components/providers/ServiceWorker';
import { ToastProvider } from '@/components/ui/Toast';
import { manrope } from '@/lib/fonts';
import '@/styles/globals.css';

export const metadata: Metadata = {
  title: { default: 'Happy People', template: '%s | Happy People' },
  description: 'HR, payroll and intranet for your whole group.',
  applicationName: 'Happy People',
  manifest: '/manifest.webmanifest',
  appleWebApp: { capable: true, title: 'Happy People', statusBarStyle: 'default' },
  icons: { icon: '/icons/icon-192.png', apple: '/icons/apple-touch-icon.png' },
  robots: { index: false, follow: false },
};

export const viewport: Viewport = {
  themeColor: '#0B2E66',
  width: 'device-width',
  initialScale: 1,
  viewportFit: 'cover',
};

export default async function RootLayout({ children }: { children: ReactNode }) {
  await headers(); // per-request render so the CSP nonce reaches Next's scripts
  return (
    <html lang="en" className={manrope.variable}>
      <body>
        <a
          href="#main"
          className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[100] focus:rounded-ctl focus:bg-navy focus:px-4 focus:py-2 focus:text-white"
        >
          Skip to content
        </a>
        <MockProvider>
          <QueryProvider>
            <ToastProvider>{children}</ToastProvider>
          </QueryProvider>
        </MockProvider>
        <ServiceWorkerRegistration />
      </body>
    </html>
  );
}
