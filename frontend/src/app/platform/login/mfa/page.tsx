import { AuthShell } from '@/components/auth/AuthShell';
import { MfaForm } from '@/components/auth/MfaForm';

export const metadata = { title: 'Platform two-factor sign in' };

export default function Page() {
  return (
    <AuthShell
      testId="page-platform-mfa"
      tag="PLATFORM"
      title="Two-factor authentication"
      subtitle="Enter the code from your authenticator app."
    >
      <MfaForm realm="platform" />
    </AuthShell>
  );
}
