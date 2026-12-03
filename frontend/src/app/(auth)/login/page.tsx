import Link from 'next/link';
import { Suspense } from 'react';
import { AuthShell } from '@/components/auth/AuthShell';
import { LoginForm } from '@/components/auth/LoginForm';

export const metadata = { title: 'Sign in' };

export default function LoginPage() {
  return (
    <div data-testid="page-login">
      <AuthShell
        title="Sign in"
        subtitle="Welcome back. Use your work account."
        footer={
          <Link href="/careers" className="font-bold text-royal hover:underline">
            View open roles
          </Link>
        }
      >
        <Suspense>
          <LoginForm />
        </Suspense>
      </AuthShell>
    </div>
  );
}
