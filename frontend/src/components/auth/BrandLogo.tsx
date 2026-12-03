import Image from 'next/image';

export function BrandLogo({
  variant = 'blue',
  height = 26,
  className,
}: {
  variant?: 'blue' | 'white';
  height?: number;
  className?: string;
}) {
  return (
    <Image
      src={variant === 'white' ? '/brand/logo-white.png' : '/brand/logo-blue.png'}
      alt="Cray"
      width={Math.round(height * (400 / 87))}
      height={height}
      priority
      className={className}
      style={{ height, width: 'auto' }}
    />
  );
}

export function TriBar({ className = 'h-1.5' }: { className?: string }) {
  return (
    <div className={`flex ${className}`} aria-hidden="true">
      <div className="bg-yellow" style={{ flex: 560 }} />
      <div className="bg-coral" style={{ flex: 280 }} />
      <div className="bg-sky" style={{ flex: 240 }} />
    </div>
  );
}
