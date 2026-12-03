import { Suspense } from 'react';
import { AuthShell } from '@/components/auth/AuthShell';
import { ResetPasswordForm } from '@/components/auth/PasswordForms';

export const metadata = { title: 'Accept your invitation' };

export default function Page() {
  return (
    <AuthShell title="Accept your invitation">
      <Suspense>
        <ResetPasswordForm invite />
      </Suspense>
    </AuthShell>
  );
}
