import { APIRequestContext, test } from '@playwright/test';
import fs from 'fs';
import os from 'os';
import path from 'path';

const LOCK_FILE = path.join(os.tmpdir(), 'kiali-playwright-bookinfo-routing.lock');
const LOCK_STALE_MS = 5 * 60 * 1000;
const LOCK_ACQUIRE_TIMEOUT_MS = 120_000;

function isProcessAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

function isStaleLock(): boolean {
  try {
    const stat = fs.statSync(LOCK_FILE);
    if (Date.now() - stat.mtimeMs > LOCK_STALE_MS) {
      return true;
    }

    const content = fs.readFileSync(LOCK_FILE, 'utf8');
    const pid = Number.parseInt(content.split(':')[0] ?? '', 10);
    return !Number.isFinite(pid) || !isProcessAlive(pid);
  } catch {
    return false;
  }
}

function tryAcquireLock(): (() => void) | undefined {
  if (isStaleLock()) {
    try {
      fs.unlinkSync(LOCK_FILE);
    } catch {
      // ignore
    }
  }

  try {
    fs.writeFileSync(LOCK_FILE, `${process.pid}:${Date.now()}`, { flag: 'wx' });
    return () => {
      try {
        fs.unlinkSync(LOCK_FILE);
      } catch {
        // ignore
      }
    };
  } catch {
    return undefined;
  }
}

/** Acquire a cross-process lock for bookinfo Gateway API wizard tests (routing + istio config). */
export async function acquireBookinfoRoutingLock(): Promise<() => void> {
  const deadline = Date.now() + LOCK_ACQUIRE_TIMEOUT_MS;
  while (Date.now() < deadline) {
    const release = tryAcquireLock();
    if (release) {
      return release;
    }
    await new Promise(resolve => setTimeout(resolve, 500));
  }
  throw new Error('Timed out acquiring bookinfo routing lock');
}

/** Run a bookinfo/reviews routing wizard test under the shared lock. */
export async function withBookinfoRoutingLock<T>(fn: () => Promise<T>): Promise<T> {
  const release = await acquireBookinfoRoutingLock();
  try {
    return await fn();
  } finally {
    release();
  }
}

let activeBookinfoRoutingLockRelease: (() => void) | undefined;

/**
 * Hold the bookinfo routing lock per test (not for the whole describe).
 * Lets gateway and routing spec files interleave across Playwright workers without
 * one file blocking the other for minutes via beforeAll.
 *
 * `beforeLock` runs before acquiring the lock: put read-only preconditions (API
 * config checks, demo-app guards) there so a slow or hung call cannot hold the
 * lock and starve every other worker waiting on it. Mutating setup stays in the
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
      testInfo.setTimeout(testInfo.timeout + LOCK_ACQUIRE_TIMEOUT_MS + 30_000);
    }
    await beforeLock?.(request);
    activeBookinfoRoutingLockRelease = await acquireBookinfoRoutingLock();
  });

  test.afterEach(() => {
    activeBookinfoRoutingLockRelease?.();
    activeBookinfoRoutingLockRelease = undefined;
  });
}
