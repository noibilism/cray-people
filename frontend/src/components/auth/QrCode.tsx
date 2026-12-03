'use client';

import qrcode from 'qrcode-generator';
import { useMemo } from 'react';

/** QR code for an `otpauth://` URI, rendered locally (the secret never leaves the browser). */
export function QrCode({ value, size = 160, alt = 'QR code for your authenticator app' }: {
  value: string;
  size?: number;
  alt?: string;
}) {
  const src = useMemo(() => {
    const qr = qrcode(0, 'M');
    qr.addData(value);
    qr.make();
    const svg = qr.createSvgTag({ cellSize: 4, margin: 2, scalable: true });
    return `data:image/svg+xml;base64,${btoa(svg)}`;
  }, [value]);
  // eslint-disable-next-line @next/next/no-img-element
  return <img alt={alt} width={size} height={size} src={src} className="rounded-lg border border-line bg-white p-2" />;
}
