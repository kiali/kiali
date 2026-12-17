import type { HttpHandler } from 'msw/http';
import { setupServer } from 'msw/node';

/** MSW server helpers for unit tests that assert real axios HTTP behavior (e.g. Api.ts headers). */
export const createTestMswServer = (...handlers: HttpHandler[]): ReturnType<typeof setupServer> =>
  setupServer(...handlers);

export const startTestMswServer = (server: ReturnType<typeof setupServer>): void => {
  server.listen({ onUnhandledFrame: 'error' });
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
