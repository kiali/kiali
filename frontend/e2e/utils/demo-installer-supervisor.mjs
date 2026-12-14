#!/usr/bin/env node
// Supervisor for Kiali demo installer scripts.
//
// The Playwright worker waits on this process but cannot be trusted to
// outlive it: when a worker dies (SIGKILL, OOM) the OS releases its SQLite
// locks immediately, while a detached installer would keep mutating the
// cluster and another worker could enter the critical section mid-install.
// This process therefore owns the installer lock for the exact lifetime of
// the installer: it survives the worker, holds the lock while the installer
// runs, and loses it only when it dies together with the installer. The
// installer runs in this process's group so a group kill reaps the whole
// script tree, and the timeout below turns that into a self-destruct that
// also releases the lock.
import { spawn } from 'node:child_process';
import { DatabaseSync } from 'node:sqlite';
import os from 'node:os';
import path from 'node:path';

const LOCK_NAME = 'demo-installer-script';
// Just above the longest script timeout: waiting longer than the worker's
// patience is pointless, and the worker's own backstop kills us at its timer.
const LOCK_WAIT_TIMEOUT = 330_000;
// SQLite primary result codes PERM, BUSY, LOCKED, READONLY, and CANTOPEN.
const RETRYABLE_LOCK_ERRORS = new Set([3, 5, 6, 8, 14]);

const argv = process.argv.slice(2);
const separator = argv.indexOf('--');
const scriptTimeout = Number(separator > 0 ? argv[separator - 1] : NaN);
const [script, ...scriptArgs] = separator >= 0 ? argv.slice(separator + 1) : [];

function fail(message) {
  console.error(`demo-installer-supervisor: ${message}`);
  process.exit(1);
}

if (!Number.isFinite(scriptTimeout) || !script) {
  fail(`usage: ${path.basename(process.argv[1])} <script-timeout-ms> -- <script> [args...]`);
}

const lockFile = path.join(os.tmpdir(), `kiali-playwright-${LOCK_NAME}.sqlite-lock`);
let db;
const deadline = Date.now() + LOCK_WAIT_TIMEOUT;
for (;;) {
  try {
    db = new DatabaseSync(lockFile);
    db.exec('BEGIN IMMEDIATE');
    break;
  } catch (error) {
    try {
      db?.close();
    } catch {
      // already closed
    }
    db = undefined;
    const { errcode, code } = error;
    // A busy database or an unwritable lock file (including one owned by
    // another user) must never let the installer start unsynchronized.
    const sqliteCode = (errcode ?? 0) & 0xff;
    const retryable = RETRYABLE_LOCK_ERRORS.has(sqliteCode) || code === 'EACCES' || code === 'EPERM';
    if (!retryable) {
      fail(`could not acquire ${LOCK_NAME} lock: ${error}`);
    }
    if (Date.now() >= deadline) {
      fail(`timed out acquiring ${LOCK_NAME} lock: ${error}`);
    }
    await new Promise(resolve => setTimeout(resolve, 250));
  }
}

const repoRoot = path.resolve(import.meta.dirname, '../../..');
const child = spawn(script, scriptArgs, { cwd: repoRoot, stdio: 'inherit' });

function release() {
  try {
    db.close();
  } catch {
    // dying anyway; the OS releases the lock on process exit
  }
}

// Expiry kills the whole group — this process included — so the lock can
// never outlive the installer.
const timer = setTimeout(() => {
  try {
    process.kill(-process.pid, 'SIGKILL');
  } catch {
    // already gone
  }
}, scriptTimeout);

child.once('error', error => {
  clearTimeout(timer);
  release();
  fail(String(error));
});

child.once('close', code => {
  clearTimeout(timer);
  release();
  process.exit(code ?? 1);
});
