import type { HttpHandler } from 'msw/http';
import { setupServer } from 'msw/node';

export type TestMswServer = ReturnType<typeof setupServer>;

/**
 * MSW server for unit tests that must exercise real axios HTTP (e.g. Api.ts headers).
 * Lifecycle: `beforeAll(() => startTestMswServer(server))`, `afterEach(() => server.resetHandlers())`,
 * `afterAll(() => stopTestMswServer(server))`.
 */
export const createTestMswServer = (...handlers: HttpHandler[]): TestMswServer => setupServer(...handlers);

export const startTestMswServer = (server: TestMswServer): void => {
  server.listen({ onUnhandledFrame: 'error' });
};

export const stopTestMswServer = (server: TestMswServer): void => {
  server.close();
};

export const headersToRecord = (headers: Headers): Record<string, string> => {
  const out: Record<string, string> = {};
  headers.forEach((value, key) => {
    out[key] = value;
  });
  return out;
};

export const getHeader = (headers: Record<string, string>, name: string): string | undefined => {
  const match = Object.keys(headers).find(key => key.toLowerCase() === name.toLowerCase());
  return match ? headers[match] : undefined;
};
