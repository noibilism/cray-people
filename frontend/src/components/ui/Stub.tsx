import { Card, PageHeader } from './Card';
import { EmptyState } from './EmptyState';

/** Placeholder for screens not built yet. Replace the whole page.tsx body. */
export function Stub({ title, description, board }: { title: string; description?: string; board?: string }) {
  return (
    <div className="space-y-5">
      <PageHeader title={title} description={description} />
      <Card>
        <EmptyState
          icon="doc"
          title="This screen is not built yet"
          description={board ? `Design board: ${board}` : undefined}
        />
      </Card>
    </div>
  );
}
