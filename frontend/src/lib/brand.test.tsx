import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import manifest from '@/app/manifest';
import OfflinePage from '@/app/offline/page';
import { Forbidden } from '@/components/auth/Forbidden';
import { titleFor } from '@/lib/nav/employee';

describe('product name', () => {
  it('is Happy People in the manifest, metadata and nav fallback', () => {
    expect(manifest().name).toBe('Happy People');
    expect(manifest().short_name).toBe('Happy People');
    // layout.tsx pulls in server-only modules, so its metadata is checked from source.
    const layout = readFileSync(join(process.cwd(), 'src/app/layout.tsx'), 'utf8');
    expect(layout).toContain("applicationName: 'Happy People'");
    expect(layout).toContain("template: '%s | Happy People'");
    expect(layout).not.toContain('Cray People');
    for (const f of ['src/app/admin/layout.tsx', 'src/app/platform/(console)/layout.tsx'])
      expect(readFileSync(join(process.cwd(), f), 'utf8')).toContain('| Happy People');
    expect(titleFor('/nowhere')).toBe('Happy People');
    expect(titleFor('/apps')).toBe('My apps');
  });

  it('is Happy People on the offline and forbidden pages', () => {
    const { unmount } = render(<OfflinePage />);
    expect(screen.getByTestId('page-offline')).toHaveTextContent('Happy People needs a connection');
    unmount();
    render(<Forbidden />);
    expect(screen.getByRole('link', { name: 'Back to Happy People' })).toBeInTheDocument();
  });
});
