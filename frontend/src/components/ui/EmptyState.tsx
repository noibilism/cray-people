import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon, type IconName } from './Icon';

export function EmptyState({
  icon = 'doc',
  title,
  description,
  action,
  className,
}: {
  icon?: IconName;
  title: string;
  description?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('flex flex-col items-center justify-center px-6 py-12 text-center', className)}>
      <span className="mb-3 flex h-12 w-12 items-center justify-center rounded-full bg-tint text-royal">
        <Icon name={icon} size={22} />
      </span>
      <h3 className="text-base font-extrabold">{title}</h3>
      {description ? <p className="mt-1 max-w-sm text-sm text-muted">{description}</p> : null}
      {action ? <div className="mt-4">{action}</div> : null}
    </div>
  );
}

export function ErrorState({
  title = 'Could not load this',
  message,
  requestId,
  onRetry,
}: {
  title?: string;
  message?: string;
  requestId?: string;
  onRetry?: () => void;
}) {
  return (
    <div role="alert" className="flex flex-col items-center px-6 py-10 text-center">
      <span className="mb-3 flex h-12 w-12 items-center justify-center rounded-full bg-bad-bg text-bad">
        <Icon name="alert" size={22} />
      </span>
      <h3 className="text-base font-extrabold">{title}</h3>
      {message ? <p className="mt-1 max-w-sm text-sm text-muted">{message}</p> : null}
      {requestId ? <p className="mt-1 font-mono text-xs text-faint">Reference {requestId}</p> : null}
      {onRetry ? (
        <button
          type="button"
          onClick={onRetry}
          className="mt-4 h-10 rounded-ctl border border-[#D5E2F5] bg-white px-4 text-sm font-bold shadow-card hover:bg-tint"
        >
          Try again
        </button>
      ) : null}
    </div>
  );
}
