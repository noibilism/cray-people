'use client';

import { useEffect, useId, useRef, type ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './Icon';

interface OverlayProps {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  children: ReactNode;
  footer?: ReactNode;
  /** Close when the backdrop is clicked (default true) */
  dismissible?: boolean;
  /** Set on the <dialog> itself, e.g. `dialog-leave-request` (qa/TESTIDS.md) */
  'data-testid'?: string;
}

/** Native <dialog>: focus trap, Esc to close and inert background come from the browser. */
function Overlay({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  dismissible = true,
  variant,
  'data-testid': testId,
}: OverlayProps & { variant: 'modal' | 'drawer' }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const descId = useId();

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);

  return (
    <dialog
      ref={ref}
      data-testid={testId}
      aria-labelledby={titleId}
      aria-describedby={description ? descId : undefined}
      onClose={onClose}
      onCancel={(e) => {
        if (!dismissible) e.preventDefault();
      }}
      onClick={(e) => {
        if (dismissible && e.target === ref.current) onClose();
      }}
      className={cn(
        'p-0 text-navy backdrop:backdrop-blur-[1px]',
        variant === 'modal'
          ? 'm-auto w-[min(560px,calc(100vw-32px))] rounded-2xl bg-white shadow-pop open:animate-slide-up'
          : 'fixed inset-y-0 left-auto right-0 m-0 h-full max-h-none w-[min(480px,100vw)] max-w-none rounded-none bg-white shadow-pop open:animate-slide-left',
      )}
    >
      {open ? (
        <div
          className="flex max-h-[90vh] flex-col"
          style={variant === 'drawer' ? { maxHeight: '100vh', height: '100vh' } : undefined}
        >
          <div className="flex items-start justify-between gap-4 border-b border-line px-6 py-4">
            <div className="min-w-0">
              <h2 id={titleId} className="text-lg font-extrabold">
                {title}
              </h2>
              {description ? (
                <p id={descId} className="mt-0.5 text-[13px] text-muted">
                  {description}
                </p>
              ) : null}
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label="Close"
              className="-mr-2 flex h-9 w-9 flex-none items-center justify-center rounded-ctl text-muted hover:bg-tint"
            >
              <Icon name="x" />
            </button>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-6 py-5">{children}</div>
          {footer ? (
            <div className="flex flex-wrap justify-end gap-2.5 border-t border-line px-6 py-4">{footer}</div>
          ) : null}
        </div>
      ) : null}
    </dialog>
  );
}

export function Modal(props: OverlayProps) {
  return <Overlay {...props} variant="modal" />;
}
export function Drawer(props: OverlayProps) {
  return <Overlay {...props} variant="drawer" />;
}
