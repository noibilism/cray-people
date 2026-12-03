import { AuthShell } from '@/components/auth/AuthShell';
import { MfaForm } from '@/components/auth/MfaForm';

export const metadata = { title: 'Two-factor sign in' };

export default function MfaPage() {
  return (
    <div data-testid="page-mfa">
      <AuthShell title="Two-factor authentication" subtitle="One more step to keep your account safe.">
        <MfaForm />
      </AuthShell>
    </div>
  );
}
