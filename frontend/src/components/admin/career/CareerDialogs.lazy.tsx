'use client';

import { lazy, Suspense, useRef, type ComponentProps, type ComponentType } from 'react';

/** The ladder forms and the map dialog are only needed once a button is pressed: load on first use, then stay mounted. */
function lazyDialog<P extends { open: boolean }>(load: () => Promise<{ default: ComponentType<P> }>): ComponentType<P> {
  const Inner = lazy(load);
  return function LazyDialog(props: P) {
    const wanted = useRef(false);
    if (props.open) wanted.current = true;
    if (!wanted.current) return null;
    return (
      <Suspense fallback={null}>
        <Inner {...(props as ComponentProps<typeof Inner>)} />
      </Suspense>
    );
  };
}

const load = () => import('./CareerDialogs');
type Mod = Awaited<ReturnType<typeof load>>;
const dialog = <K extends keyof Mod>(pick: K) =>
  lazyDialog<ComponentProps<Mod[K] extends ComponentType<infer P> ? ComponentType<P & { open: boolean }> : never>>(() =>
    load().then((m) => ({ default: m[pick] as never })),
  );

export const FamilyDialog = dialog('FamilyDialog');
export const LevelDialog = dialog('LevelDialog');
export const NoteDialog = dialog('NoteDialog');
export const CompetencyDialog = dialog('CompetencyDialog');
export const MapDialog = dialog('MapDialog');
