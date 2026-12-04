'use client';

import { lazy, Suspense, useRef, type ComponentProps, type ComponentType } from 'react';
import type { PersonDetail } from '@/features/people/schemas';

/**
 * The record's edit dialogs are large (forms, pickers, validation) and nothing shows them until a button is pressed,
 * so they load on first use and stay mounted afterwards (keeps the close animation and focus return).
 * `isOpen` says when a dialog wants to be shown, whatever its own open prop looks like.
 */
function lazyDialog<P extends object>(
  load: () => Promise<{ default: ComponentType<P> }>,
  isOpen: (p: P) => boolean,
): ComponentType<P> {
  const Inner = lazy(load);
  return function LazyDialog(props: P) {
    const wanted = useRef(false);
    if (isOpen(props)) wanted.current = true;
    if (!wanted.current) return null;
    return (
      <Suspense fallback={null}>
        <Inner {...(props as ComponentProps<typeof Inner>)} />
      </Suspense>
    );
  };
}

interface DialogProps {
  person: PersonDetail;
  open: boolean;
  onClose: () => void;
}
const byOpen = (p: { open: boolean }) => p.open;
const load = () => import('./PersonTabDialogs');
type Mod = Awaited<ReturnType<typeof load>>;
const dialog = (pick: (m: Mod) => ComponentType<DialogProps>) =>
  lazyDialog<DialogProps>(() => load().then((m) => ({ default: pick(m) })), byOpen);

export const EditPersonalDialog = dialog((m) => m.EditPersonalDialog);
export const EditContactDialog = dialog((m) => m.EditContactDialog);
export const EditAddressDialog = dialog((m) => m.EditAddressDialog);
export const EmergencyContactDialog = dialog((m) => m.EmergencyContactDialog);
export const EditJobDialog = dialog((m) => m.EditJobDialog);
export const BankDialog = dialog((m) => m.BankDialog);
export const TaxPensionDialog = dialog((m) => m.TaxPensionDialog);
export const DocumentDialog = dialog((m) => m.DocumentDialog);
export const HistoryNoteDialog = dialog((m) => m.HistoryNoteDialog);
export const AdjustLeaveDialog = dialog((m) => m.AdjustLeaveDialog);
export const AssignDeviceDialog = dialog((m) => m.AssignDeviceDialog);
export const AssignCourseDialog = dialog((m) => m.AssignCourseDialog);

export const RejectDocumentDialog = lazyDialog<{
  person: PersonDetail;
  doc: { id: string; name: string } | null;
  onClose: () => void;
}>(() => load().then((m) => ({ default: m.RejectDocumentDialog })), (p) => p.doc !== null);

export const LoginRolesDialog = lazyDialog<DialogProps & { userId: string; current: string[] }>(
  () => load().then((m) => ({ default: m.LoginRolesDialog })),
  byOpen,
);

const loadBio = () => import('./BioDialogs');
type BioMod = Awaited<ReturnType<typeof loadBio>>;
const bioDialog = (pick: (m: BioMod) => ComponentType<DialogProps>) =>
  lazyDialog<DialogProps>(() => loadBio().then((m) => ({ default: pick(m) })), byOpen);

export const HealthDialog = bioDialog((m) => m.HealthDialog);
export const NextOfKinDialog = bioDialog((m) => m.NextOfKinDialog);
export const DependantDialog = bioDialog((m) => m.DependantDialog);
