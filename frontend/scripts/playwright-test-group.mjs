#!/usr/bin/env node
/**
 * Run a tag-filtered Playwright suite for Jenkins TEST_TAGS.
 *
 * The filter must go through Playwright's CLI (--grep / --grep-invert): every
 * project in playwright.config.ts defines its own grep, and a project-level
 * grep overrides any grep set at the config top level, so an env-based
 * PLAYWRIGHT_GREP was silently ignored (any tag selected all ~817 tests).
 * CLI grep intersects with each project's suite tag and keeps project
 * dependencies (auth setup) running. A filter matching zero scenarios fails
 * the run (--pass-with-no-tests removed) so a typo'd tag cannot pass green.
 */
import { spawnSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const frontendRoot = path.resolve(__dirname, '..');
const playwrightBin = path.join(frontendRoot, 'node_modules', '.bin', 'playwright');

const args = ['test'];
if (process.env.PLAYWRIGHT_GREP) {
  args.push('--grep', process.env.PLAYWRIGHT_GREP);
}
if (process.env.PLAYWRIGHT_GREP_INVERT) {
  args.push('--grep-invert', process.env.PLAYWRIGHT_GREP_INVERT);
}
// Unique blob so Jenkins combine:reports can merge with other suite zips (Cypress results-[hash].xml).
const env = { ...process.env, PLAYWRIGHT_BLOB_NAME: process.env.PLAYWRIGHT_BLOB_NAME ?? 'test-group' };

console.log(
  `Running filtered tests (grep=${process.env.PLAYWRIGHT_GREP ?? '<none>'}, grepInvert=${
    process.env.PLAYWRIGHT_GREP_INVERT ?? '<none>'
  })...`
);
const result = spawnSync(playwrightBin, args, {
  cwd: frontendRoot,
  env,
  stdio: 'inherit'
});
process.exit(result.status ?? 1);
