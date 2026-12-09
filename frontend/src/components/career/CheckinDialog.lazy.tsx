'use client';

import { lazy, Suspense, useRef } from 'react';
import type { CheckinDialogProps } from './CheckinDialog';

const Inner = lazy(() => import('./CheckinDialog'));

/** The confirm dialog is only needed once someone presses Confirm, so it loads on first use and then stays mounted. */
export function CheckinDialog(props: CheckinDialogProps) {
  const wanted = useRef(false);
  if (props.open) wanted.current = true;
  if (!wanted.current) return null;
  return (
    <Suspense fallback={null}>
      <Inner {...props} />
    </Suspense>
  );
}
