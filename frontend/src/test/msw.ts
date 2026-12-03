import { afterAll, afterEach, beforeAll } from 'vitest';
import { server } from '@/mocks/server';

/** Call at the top of a test file to run it against the shared MSW handlers. */
export function setupMockApi() {
  beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
  afterEach(() => server.resetHandlers());
  afterAll(() => server.close());
  return server;
}
