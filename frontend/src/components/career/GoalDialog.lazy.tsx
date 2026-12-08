'use client';

import { lazy, Suspense, useRef } from 'react';
import type { GoalDialogProps } from './GoalDialog';

const Inner = lazy(() => import('./GoalDialog'));

/** The goal form is only needed once someone presses Add or Edit, so it loads on first use and then stays mounted. */
export function GoalDialog(props: GoalDialogProps) {
  const wanted = useRef(false);
  if (props.open) wanted.current = true;
  if (!wanted.current) return null;
  return (
    <Suspense fallback={null}>
      <Inner {...props} />
    </Suspense>
  );
}
