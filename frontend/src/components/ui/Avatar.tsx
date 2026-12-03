import Image from 'next/image';
import { cn } from '@/lib/cn';
import { initials } from '@/lib/format';

const PALETTE = ['#B4CDED', '#F6CD58', '#F9B4B4', '#CFE8D8', '#D9CFF0'];

export function colorFor(seed: string): string {
  let h = 0;
  for (let i = 0; i < seed.length; i++) h = (h * 31 + seed.charCodeAt(i)) >>> 0;
  return PALETTE[h % PALETTE.length] as string;
}

export function Avatar({
  name,
  src,
  size = 40,
  className,
}: {
  name: string;
  src?: string | null;
  size?: number;
  className?: string;
}) {
  if (src) {
    return (
      <Image
        src={src}
        alt=""
        width={size}
        height={size}
        unoptimized
        className={cn('flex-none rounded-full object-cover', className)}
        style={{ width: size, height: size }}
      />
    );
  }
  return (
    <span
      aria-hidden="true"
      className={cn(
        'inline-flex flex-none select-none items-center justify-center rounded-full font-extrabold text-navy shadow-[inset_0_0_0_1px_rgba(11,46,102,.06)]',
        className,
      )}
      style={{
        width: size,
        height: size,
        background: colorFor(name),
        fontSize: Math.max(11, Math.round(size * 0.4)),
      }}
    >
      {initials(name)}
    </span>
  );
}

export function Person({
  name,
  sub,
  src,
  size = 36,
  className,
}: {
  name: string;
  sub?: string | null;
  src?: string | null;
  size?: number;
  className?: string;
}) {
  return (
    <div className={cn('flex min-w-0 items-center gap-3', className)}>
      <Avatar name={name} src={src} size={size} />
      <div className="min-w-0">
        <p className="truncate text-sm font-bold">{name}</p>
        {sub ? <p className="truncate text-xs text-muted">{sub}</p> : null}
      </div>
    </div>
  );
}
