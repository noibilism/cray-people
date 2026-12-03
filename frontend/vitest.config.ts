import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [react()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  test: {
    environment: 'jsdom',
    globals: true,
    env: { NEXT_PUBLIC_API_URL: 'http://api.test' },
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    coverage: {
      provider: 'v8',
      include: ['src/lib/**', 'src/components/ui/**'],
      // lib/server needs a Next request scope (cookies/headers); it is exercised by the browser e2e run instead.
      exclude: ['**/*.test.*', '**/index.ts', 'src/lib/server/**'],
      reporter: ['text-summary', 'text'],
      thresholds: { lines: 70, statements: 70, functions: 70, branches: 60 },
    },
  },
});
