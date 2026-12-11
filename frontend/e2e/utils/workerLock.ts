import { test, type TestInfo } from '@playwright/test';
import os from 'os';
import path from 'path';
import { DatabaseSync } from 'node:sqlite';
import { setTimeout as delay } from 'timers/promises';

const LOCK_TIMEOUT = 120_000;
// SQLite primary result codes PERM, BUSY, LOCKED, READONLY, and CANTOPEN.
const RETRYABLE_LOCK_ERRORS = new Set([3, 5, 6, 8, 14]);

function closeLock(db: DatabaseSync, name: string): void {
  try {
    db.close();
  } catch (error) {
    console.warn(`Could not close ${name} lock: ${error}`);
  }
}

/**
 * Hold an OS-backed SQLite write lock on a local file. The OS releases it when
 * the worker exits, even after SIGKILL or PID reuse. Keep the file in place so
 * every waiter locks the same inode, regardless of its age.
 */
export async function acquireWorkerLock(name: string, timeout = LOCK_TIMEOUT): Promise<() => void> {
  const filename = path.join(os.tmpdir(), `kiali-playwright-${name}.sqlite-lock`);
  const deadline = performance.now() + timeout;
  let lastError: unknown;
  do {
    let db: DatabaseSync | undefined;
    try {
      db = new DatabaseSync(filename);
      db.exec('BEGIN IMMEDIATE');
      const owner = db;
      return () => closeLock(owner, name);
    } catch (error) {
      if (db) {
        closeLock(db, name);
      }
      // A busy database or an unwritable lock file (including one owned by
      // another user) must never allow the caller into the critical section.
      const { errcode, code } = error as { errcode?: number; code?: string };
      const sqliteCode = (errcode ?? 0) & 0xff;
      if (!RETRYABLE_LOCK_ERRORS.has(sqliteCode) && code !== 'EACCES' && code !== 'EPERM') {
        throw new Error(`Could not acquire ${name} lock`, { cause: error });
      }
      lastError = error;
    }
    await delay(Math.max(0, Math.min(250, deadline - performance.now())));
  } while (performance.now() < deadline);
  throw new Error(`Timed out acquiring ${name} lock: ${lastError}`, { cause: lastError });
}

// Playwright exposes the test timeout even when setTimeout targets a separate hook or fixture.
const hookSetupTime = new WeakMap<TestInfo, number>();

/** Leave the caller its original Playwright timeout after a bounded setup or lock wait. */
export async function withSetupTime<T>(timeout: number, run: () => Promise<T>): Promise<T> {
  const info = test.info();
  const original = info.timeout;
  if (!original) {
    return run();
  }
  const start = Date.now();
  const priorHookTime = hookSetupTime.get(info) ?? 0;
  info.setTimeout(original + priorHookTime + timeout);
  const separateSlot = info.timeout === original;
  try {
    return await run();
  } finally {
    let elapsed = Date.now() - start;
    if (separateSlot) {
      elapsed += priorHookTime;
      hookSetupTime.set(info, elapsed);
    }
    info.setTimeout(original + elapsed);
  }
}
