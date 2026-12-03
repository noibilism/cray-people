'use client';

import { ErrorState } from '@/components/ui/EmptyState';

export default function GlobalError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <main id="main" className="flex min-h-dvh items-center justify-center bg-page px-4">
      <div className="w-full max-w-md rounded-card border border-line bg-white shadow-card">
        <ErrorState
          title="Something went wrong"
          message="An unexpected error occurred. Try again, and contact support if it keeps happening."
          requestId={error.digest}
          onRetry={reset}
        />
      </div>
    </main>
  );
}
