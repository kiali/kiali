import { APIRequestContext, test } from '@playwright/test';
import { acquireWorkerLock, LOCK_TIMEOUT } from './workerLock';

let activeBookinfoRoutingLockRelease: (() => void) | undefined;

/**
 * Hold the bookinfo routing lock per test (not for the whole describe).
 * Lets gateway and routing spec files interleave across Playwright workers without
 * one file blocking the other for minutes via beforeAll.
 *
 * `beforeLock` runs before acquiring the lock: put read-only preconditions there
 * so a slow check cannot hold the lock and starve other workers. Mutating setup stays in the
 * spec's own beforeEach, which runs after the lock is acquired.
 */
export function useBookinfoRoutingLockPerTest(beforeLock?: (request: APIRequestContext) => Promise<void>): void {
  test.beforeEach(async ({ request }, testInfo) => {
    // beforeLock preconditions and the lock wait both run before the test body,
    // so reserve their worst-case cost on top of whatever the spec declares.
    // The previous max(floor, declared) form gave a spec declaring 180s no
    // reserve at all: a slow kubectl guard + stalled /api/config consumed the
    // whole budget inside the hook while the test body never ran.
    if (testInfo.timeout > 0) {
      testInfo.setTimeout(testInfo.timeout + LOCK_TIMEOUT + 30_000);
    }
    await beforeLock?.(request);
    activeBookinfoRoutingLockRelease = await acquireWorkerLock('bookinfo-routing');
  });

  test.afterEach(() => {
    activeBookinfoRoutingLockRelease?.();
    activeBookinfoRoutingLockRelease = undefined;
  });
}
