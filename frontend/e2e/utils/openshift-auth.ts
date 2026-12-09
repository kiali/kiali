import { expect, type Page } from '@playwright/test';
import { kialiUrl } from './kialiUrl';

type OpenShiftLoginOptions = {
  authProvider?: string;
  password: string;
  username: string;
};

/**
 * OpenShift OAuth login (htpasswd IdP). Follows cross-origin redirects natively.
 *
 * Prefer page.request (shares browser cookies) over the standalone request fixture,
 * which has no session and gets 401 on /api/status after login.
 */
export async function loginOpenShift(
  page: Page,
  { authProvider, password, username }: OpenShiftLoginOptions
): Promise<void> {
  if (!password) {
    throw new Error('Password is required for openshift auth. Set PLAYWRIGHT_PASSWD (or PASSWD).');
  }

  await page.goto('/');
  await clickAuthProviderIfPresent(page, authProvider);

  await page.locator('#inputUsername').waitFor({ state: 'visible', timeout: 60_000 });
  await page.locator('#inputUsername').fill(username);
  await page.locator('#inputPassword').fill(password);
  await page.locator('button[type="submit"]').click();

  // Land back on Kiali console after OAuth redirect
  await expect(page).toHaveURL(/\/(console|kiali)/, { timeout: 120_000 });
  const status = await page.request.get(kialiUrl('/api/status'));
  expect(status.ok(), `Expected /api/status OK after openshift login, got ${status.status()}`).toBeTruthy();
}

/** Submit OpenShift login form without waiting for a successful Kiali redirect. */
export async function submitOpenShiftLoginForm(
  page: Page,
  { authProvider, password, username }: OpenShiftLoginOptions
): Promise<void> {
  await page.goto('/');
  await completeOpenShiftLoginForm(page, { authProvider, password, username });
}

/**
 * Fill and submit the OpenShift login form on whatever page is currently open —
 * for re-logins already sitting on an IdP page (e.g. cluster switch in the
 * profile dropdown), where navigating to '/' would restart the flow.
 */
export async function completeOpenShiftLoginForm(
  page: Page,
  { authProvider, password, username }: OpenShiftLoginOptions
): Promise<void> {
  await clickAuthProviderIfPresent(page, authProvider);
  await page.locator('#inputUsername').waitFor({ state: 'visible', timeout: 60_000 });
  await page.locator('#inputUsername').fill(username);
  await page.locator('#inputPassword').fill(password);
  await page.locator('button[type="submit"]').click();
}

async function clickAuthProviderIfPresent(page: Page, authProvider?: string): Promise<void> {
  if (!authProvider) {
    return;
  }
  // Wait for the IdP link instead of probing with isVisible(), which returns
  // immediately and silently skips the click when the page has not rendered
  // the IdP list yet. A click timeout means there is no selection page
  // (active session or single-IdP redirect).
  const idp = page.getByRole('link', { name: authProvider, exact: true });
  await idp.click({ timeout: 15_000 }).catch(() => undefined);
}

export function playwrightCredentials(): {
  authProvider: string;
  password: string;
  username: string;
} {
  return {
    username: process.env.PLAYWRIGHT_USERNAME ?? process.env.USERNAME ?? 'jenkins',
    password: process.env.PLAYWRIGHT_PASSWD ?? process.env.PASSWD ?? '',
    authProvider: process.env.PLAYWRIGHT_AUTH_PROVIDER ?? process.env.AUTH_PROVIDER ?? ''
  };
}

/**
 * Credentials for a specific cluster's IdP (e.g. WEST_USERNAME / WEST_PASSWD),
 * used when switching clusters in the profile dropdown forces a re-login.
 */
export function clusterCredentials(cluster: string): {
  authProvider: string;
  password: string;
  username: string;
} {
  const upper = cluster.toUpperCase();
  return {
    username: process.env[`PLAYWRIGHT_${upper}_USERNAME`] ?? process.env[`${upper}_USERNAME`] ?? 'jenkins',
    password: process.env[`PLAYWRIGHT_${upper}_PASSWD`] ?? process.env[`${upper}_PASSWD`] ?? '',
    authProvider: process.env.PLAYWRIGHT_AUTH_PROVIDER ?? process.env.AUTH_PROVIDER ?? ''
  };
}
