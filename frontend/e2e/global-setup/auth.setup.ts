import { test as setup, expect } from '@playwright/test';
import fs from 'fs';
import path from 'path';
import { AUTH_FILE } from '../utils/auth';
import { kialiUrl } from '../utils/kialiUrl';
import { waitForKialiReady } from '../utils/transition';
import { loginOpenId } from '../utils/openid-auth';
import { loginOpenShift, playwrightCredentials } from '../utils/openshift-auth';

/** Per-request timeout for setup API calls (global actionTimeout is 40s — too low for cold OSSM routes). */
const SETUP_API_TIMEOUT_MS = 60_000;

type AuthInfo = {
  strategy?: string;
};

/**
 * Auth setup project — waits for /healthz, then reads /api/auth/info and persists
 * storageState for suite projects.
 *
 * Supports anonymous (local), openshift (Jenkins OCP htpasswd), and openid (Keycloak).
 * Token remains for later phases. Jenkins OSSM routes may be slow; waitForKialiReady runs first.
 */
setup('authenticate', async ({ page, request }) => {
  fs.mkdirSync(path.dirname(AUTH_FILE), { recursive: true });

  await waitForKialiReady(request);

  const authResponse = await request.get(kialiUrl('/api/auth/info'), { timeout: SETUP_API_TIMEOUT_MS });
  expect(authResponse.ok()).toBeTruthy();
  const authInfo = (await authResponse.json()) as AuthInfo;
  const strategy = authInfo.strategy ?? 'anonymous';

  if (strategy === 'anonymous') {
    await page.goto(kialiUrl('/console/overview?refresh=0'));
    const status = await request.get(kialiUrl('/api/status'), { timeout: SETUP_API_TIMEOUT_MS });
    expect(status.ok()).toBeTruthy();
  } else if (strategy === 'openshift') {
    const { username, password, authProvider } = playwrightCredentials();
    await loginOpenShift(page, {
      authProvider,
      password,
      username
    });
  } else if (strategy === 'openid') {
    const { username, password } = playwrightCredentials();
    await loginOpenId(page, { password, username });
  } else {
    // Write empty storageState before failing so dependent projects produce JUnit
    // output (skipped) instead of crashing with zero results, which breaks Jenkins.
    fs.writeFileSync(AUTH_FILE, JSON.stringify({ cookies: [], origins: [] }));
    const implemented = ['anonymous', 'openid', 'openshift'];
    expect(
      implemented,
      `Auth strategy "${strategy}" is not implemented in auth.setup.ts — add support or switch to: ${implemented.join(', ')}`
    ).toContain(strategy);
  }

  await page.context().storageState({ path: AUTH_FILE });
});
