import Link from 'next/link';
import { AuthShell } from '@/components/auth/AuthShell';
import { ForgotPasswordForm } from '@/components/auth/PasswordForms';

export const metadata = { title: 'Reset your password' };

export default function Page() {
  return (
    <AuthShell
      title="Reset your password"
      subtitle="Enter your work email and we will send you a link."
      footer={
        <Link href="/login" className="font-bold text-royal hover:underline">
          Back to sign in
        </Link>
      }
    >
      <ForgotPasswordForm />
    </AuthShell>
  );
}
