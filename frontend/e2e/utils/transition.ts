import type { APIRequestContext, Page } from '@playwright/test';
import { expect } from '@playwright/test';

import { kialiUrl } from './kialiUrl';

const sleep = (ms: number): Promise<void> => new Promise(resolve => setTimeout(resolve, ms));

/**
 * Poll until Kiali responds on /healthz.
 *
 * KinD CI usually answers quickly; OpenShift routes on Jenkins (OSSM upstream jobs)
 * can take minutes after the deployment is "ready". auth.setup calls this before
 * /api/auth/info so a slow route is not mistaken for an auth bug.
 */
export async function waitForKialiReady(
  request: APIRequestContext,
  timeoutMs = 180_000,
  perRequestTimeoutMs = 30_000
): Promise<void> {
  const healthUrl = kialiUrl('/healthz');
  const deadline = Date.now() + timeoutMs;
  let lastError = '';

  while (Date.now() < deadline) {
    try {
      const response = await request.get(healthUrl, { timeout: perRequestTimeoutMs });
      if (response.ok()) {
        return;
      }
      lastError = `HTTP ${response.status()}`;
    } catch (error) {
      lastError = error instanceof Error ? error.message : String(error);
    }
    await sleep(2_000);
  }

  throw new Error(`Kiali not ready at ${healthUrl} within ${timeoutMs}ms (last: ${lastError})`);
}

/**
 * Wait until Kiali finished its loading screens / login form / spinner.
 */
export const waitForLoadingComplete = async (page: Page): Promise<void> => {
  await expect(page.getByTestId('loading-screen')).toHaveCount(0);
  await expect(page.getByTestId('login-form')).toHaveCount(0);
  await expect(page.locator('#loading_kiali_spinner')).toHaveCount(0);
};

/** Click the page refresh control when present, then wait for Kiali to finish loading. */
export async function clickRefreshAndWait(page: Page): Promise<void> {
  const refresh = page.getByTestId('refresh-button');
  if (await refresh.isVisible()) {
    await refresh.click();
    await waitForLoadingComplete(page);
  }
}
