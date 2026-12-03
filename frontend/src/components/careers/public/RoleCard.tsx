import Link from 'next/link';
import { Icon } from '@/components/ui/Icon';
import { roleMeta, type PublicVacancy } from '@/features/careers/public';

export function RoleCard({ v, href }: { v: PublicVacancy; href: string }) {
  return (
    <Link
      href={href}
      data-testid="vacancy-card"
      className="group flex items-center justify-between gap-4 rounded-card border border-line bg-white p-5 shadow-card transition-colors hover:border-royal"
    >
      <span className="min-w-0">
        <span className="block text-[17px] font-extrabold tracking-tight">{v.title}</span>
        <span className="mt-1 block text-sm text-muted">{roleMeta(v)}</span>
        {v.department ? (
          <span className="mt-2 inline-block rounded-full bg-tint px-2.5 py-[3px] text-xs font-bold text-royal">{v.department}</span>
        ) : null}
      </span>
      <span className="flex flex-none items-center gap-1 text-sm font-bold text-royal">
        View role
        <Icon name="chevronRight" size={16} className="transition-transform group-hover:translate-x-0.5" />
      </span>
    </Link>
  );
}
