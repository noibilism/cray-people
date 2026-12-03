/* Standalone mock of the Goravel API so the frontend runs without the backend.
   `npm run mock-api` then `API_INTERNAL_URL=http://localhost:8080 npm run dev`.
   Page agents add handlers in src/mocks/handlers.ts. */
import { createServer } from '@mswjs/http-middleware';
import { handlers } from '../src/mocks/handlers';

const port = Number(process.env.MOCK_API_PORT ?? 8080);
const server = createServer(...handlers);
server.listen(port, () => console.log(`mock API listening on http://localhost:${port}`));
