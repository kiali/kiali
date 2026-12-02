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
 *
 * A tag filter must be paired with PLAYWRIGHT_PROJECT: the CLI grep applies
 * to every project, so a tag like @offline (dual-tagged onto live suites)
 * would also run live-cluster projects whose setup installs demo apps and
 * patches the in-cluster Kiali. Jenkins must pass the intended project
 * alongside the tag filter.
 */
import { spawnSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const frontendRoot = path.resolve(__dirname, '..');
const playwrightBin = path.join(frontendRoot, 'node_modules', '.bin', 'playwright');

const hasTagFilter = Boolean(process.env.PLAYWRIGHT_GREP || process.env.PLAYWRIGHT_GREP_INVERT);
if (hasTagFilter && !process.env.PLAYWRIGHT_PROJECT) {
  console.error(
    'PLAYWRIGHT_GREP/PLAYWRIGHT_GREP_INVERT require PLAYWRIGHT_PROJECT. ' +
      'A CLI grep applies to every project, so a tag-only filter crosses test ' +
      'environments (e.g. @offline also runs live-cluster projects whose setup ' +
      'installs demo apps and patches the in-cluster Kiali). Pass the intended ' +
      'project, e.g. PLAYWRIGHT_PROJECT=offline.'
  );
  process.exit(1);
}

const args = ['test'];
if (process.env.PLAYWRIGHT_PROJECT) {
  for (const project of process.env.PLAYWRIGHT_PROJECT.split(',')) {
    args.push('--project', project.trim());
  }
}
if (process.env.PLAYWRIGHT_GREP) {
  args.push('--grep', process.env.PLAYWRIGHT_GREP);
}
if (process.env.PLAYWRIGHT_GREP_INVERT) {
  args.push('--grep-invert', process.env.PLAYWRIGHT_GREP_INVERT);
}
// Unique blob so Jenkins combine:reports can merge with other suite zips (Cypress results-[hash].xml).
const env = { ...process.env, PLAYWRIGHT_BLOB_NAME: process.env.PLAYWRIGHT_BLOB_NAME ?? 'test-group' };

console.log(
  `Running filtered tests (project=${process.env.PLAYWRIGHT_PROJECT ?? '<none>'}, grep=${
    process.env.PLAYWRIGHT_GREP ?? '<none>'
  }, grepInvert=${process.env.PLAYWRIGHT_GREP_INVERT ?? '<none>'})...`
);
const result = spawnSync(playwrightBin, args, {
  cwd: frontendRoot,
  env,
  stdio: 'inherit'
});
process.exit(result.status ?? 1);
