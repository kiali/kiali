import { test, type TestInfo } from '@playwright/test';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { setTimeout as delay } from 'timers/promises';

export const LOCK_TIMEOUT = 120_000;

function hasCode(error: unknown, ...codes: string[]): boolean {
  return codes.includes((error as NodeJS.ErrnoException).code ?? '');
}

function releaseOwner(directory: string, owner: string): void {
  try {
    fs.unlinkSync(path.join(directory, owner));
    fs.rmdirSync(directory);
  } catch (error) {
    // Another waiter can replace the empty directory as soon as the owner is removed.
    if (!hasCode(error, 'ENOENT', 'ENOTEMPTY', 'EEXIST')) {
      throw error;
    }
  }
}

function releaseDeadOwner(directory: string): void {
  let owner: string | undefined;
  try {
    [owner] = fs.readdirSync(directory);
  } catch (error) {
    if (!hasCode(error, 'ENOENT')) {
      throw error;
    }
  }
  if (owner) {
    try {
      process.kill(Number(owner.split('-')[0]), 0);
    } catch (error) {
      if (hasCode(error, 'ESRCH')) {
        releaseOwner(directory, owner);
      }
    }
  }
}

/** Publish a nonempty directory atomically. Only the worker's unique marker can release its claim. */
export async function acquireWorkerLock(name: string, timeout = LOCK_TIMEOUT): Promise<() => void> {
  const directory = path.join(os.tmpdir(), `kiali-playwright-${name}.lockdir`);
  const claim = fs.mkdtempSync(`${directory}-`);
  const owner = `${process.pid}-${path.basename(claim)}`;
  try {
    fs.writeFileSync(path.join(claim, owner), '');
    const deadline = Date.now() + timeout;
    do {
      try {
        fs.renameSync(claim, directory);
        return () => releaseOwner(directory, owner);
      } catch (error) {
        if (!hasCode(error, 'ENOTEMPTY', 'EEXIST')) {
          throw error;
        }
      }
      releaseDeadOwner(directory);
      await delay(250);
    } while (Date.now() < deadline);
    throw new Error(`Timed out acquiring ${name} lock`);
  } finally {
    fs.rmSync(claim, { recursive: true, force: true });
  }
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

export async function withWorkerLock(name: string, run: () => Promise<void>, timeout = LOCK_TIMEOUT): Promise<void> {
  const release = await withSetupTime(timeout, () => acquireWorkerLock(name, timeout));
  try {
    await run();
  } finally {
    release();
  }
}
