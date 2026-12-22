import { execSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const frontendDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const workerPath = join(frontendDir, 'public', 'mockServiceWorker.js');
const versionPath = join(frontendDir, '.msw-worker-version');
const requireFromFrontend = createRequire(join(frontendDir, 'package.json'));

const mswVersion = requireFromFrontend('msw/package.json').version;
const bundledWorkerPath = requireFromFrontend.resolve('msw/mockServiceWorker.js');
const bundledWorker = readFileSync(bundledWorkerPath);

const workerIsCurrent =
  existsSync(workerPath) && readFileSync(workerPath).equals(bundledWorker);

if (!workerIsCurrent) {
  execSync('npx msw init public/ --save=false', { cwd: frontendDir, stdio: 'inherit' });
  writeFileSync(versionPath, `${mswVersion}\n`);
}