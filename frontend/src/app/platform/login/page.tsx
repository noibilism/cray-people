import { Suspense } from 'react';
import { AuthShell } from '@/components/auth/AuthShell';
import { LoginForm } from '@/components/auth/LoginForm';

export const metadata = { title: 'Platform sign in' };

export default function PlatformLoginPage() {
  return (
    <AuthShell
      testId="page-platform-login"
      tag="PLATFORM"
      title="Platform console"
      subtitle="Super admin access. Two-factor authentication is required."
    >
      <Suspense>
        <LoginForm realm="platform" />
      </Suspense>
    </AuthShell>
  );
}
