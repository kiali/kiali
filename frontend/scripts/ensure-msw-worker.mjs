import { execSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const frontendDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const workerPath = join(frontendDir, 'public', 'mockServiceWorker.js');
const versionPath = join(frontendDir, '.msw-worker-version');

const mswVersion = createRequire(join(frontendDir, 'package.json'))('msw/package.json').version;
const recordedVersion = existsSync(versionPath) ? readFileSync(versionPath, 'utf8').trim() : '';

if (!existsSync(workerPath) || recordedVersion !== mswVersion) {
  execSync('npx msw init public/ --save=false', { cwd: frontendDir, stdio: 'inherit' });
  writeFileSync(versionPath, `${mswVersion}\n`);
}