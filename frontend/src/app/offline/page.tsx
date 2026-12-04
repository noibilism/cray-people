import { EmptyState } from '@/components/ui/EmptyState';

export const metadata = { title: 'Offline' };
export default function OfflinePage() {
  return (
    <main id="main" data-testid="page-offline" className="flex min-h-dvh items-center justify-center bg-page px-4">
      <EmptyState
        icon="wifiOff"
        title="You are offline"
        description="Happy People needs a connection for live data. Reconnect and try again."
      />
    </main>
  );
}
