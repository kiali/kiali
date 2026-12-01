import { expect, type Locator, type Page } from '@playwright/test';
import { colExists } from './table';
import { waitForLoadingComplete } from './transition';

/**
 * PF Tabs clips tabs that don't fit behind "Scroll back"/"Scroll forward"
 * buttons. A clipped tab still passes Playwright's visibility check, so measure
 * the tab box against its tablist and page through the scroll buttons until the
 * tab is fully inside the visible region. No-op when the whole row fits.
 */
export async function scrollTabIntoView(tabs: Locator, tab: string): Promise<void> {
  const target = tabs.getByRole('tab', { name: tab, exact: true });
  await expect(target).toBeAttached();

  const clipped = async (): Promise<boolean> =>
    target.evaluate(el => {
      const list = el.closest('[role="tablist"]');
      if (!list) {
        return false;
      }
      const tabBox = el.getBoundingClientRect();
      const listBox = list.getBoundingClientRect();
      return tabBox.left < listBox.left - 1 || tabBox.right > listBox.right + 1;
    });

  if (!(await clipped())) {
    return;
  }

  const scrollForward = tabs.getByRole('button', { name: 'Scroll forward' });
  await expect(async () => {
    // PF aligns the first out-of-view tab to the list edge on each click, so
    // the target only moves toward the visible region, never past it.
    await scrollForward.click();
    // The list scrolls smoothly; let the position settle before re-measuring.
    await expect(async () => {
      expect(await clipped()).toBe(false);
    }).toPass({ timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
}

export async function openDetailsTab(page: Page, tab: string): Promise<void> {
  const tabsRoot = page.locator('#basic-tabs');
  // PF Tabs renders role="tab" buttons; no class-based fallback.
  await scrollTabIntoView(tabsRoot, tab);
  await tabsRoot.getByRole('tab', { name: tab, exact: true }).click();
  await waitForLoadingComplete(page);
}

export async function expectClusterColumnHidden(page: Page): Promise<void> {
  await colExists(page, 'Cluster', false);
}

export type DetailsCardKind = 'App' | 'Service' | 'Workload';

const detailsCardTestId: Record<DetailsCardKind, string> = {
  App: 'app-details-card',
  Service: 'service-details-card',
  Workload: 'workload-details-card'
};

export async function expectClusterBadge(page: Page, cluster: string, kind: DetailsCardKind): Promise<void> {
  await expect(page.getByTestId(detailsCardTestId[kind])).toContainText(cluster);
}

export async function expectLinksContainCluster(page: Page, cluster: string): Promise<void> {
  await expect(
    page.locator(`a[href*="clusterName=${cluster}"], button[data-href*="clusterName=${cluster}"]`).first()
  ).toBeVisible();
}

export async function expectTrafficClusterColumns(page: Page): Promise<void> {
  await expect(page.locator('th[data-label="Cluster"]')).toHaveCount(2);
}

export async function expectEmptyTrafficTab(page: Page): Promise<void> {
  await openDetailsTab(page, 'Traffic');
  await expect(page.getByRole('heading', { name: 'No Inbound Traffic' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'No Outbound Traffic' })).toBeVisible();
}

export async function expectEmptyMinigraph(page: Page): Promise<void> {
  await expect(page.locator('#MiniGraphCard')).toContainText('Empty Graph');
}

export async function expectNoTraces(page: Page): Promise<void> {
  await openDetailsTab(page, 'Traces');
  await expect(page.getByTestId('empty-traces')).toContainText('No trace results');
}

export async function expectMetricsChartsLoaded(
  page: Page,
  tab: 'Inbound Metrics' | 'Outbound Metrics',
  dashboardUrlPart: string
): Promise<void> {
  const responsePromise = page.waitForResponse(response => response.url().includes(dashboardUrlPart));
  await openDetailsTab(page, tab);
  await responsePromise;
  await expect(page.getByTestId('metrics-chart').first()).toBeVisible();
}

export async function expectMetricsChartsNoData(
  page: Page,
  tab: 'Inbound Metrics' | 'Outbound Metrics',
  dashboardUrlPart: string
): Promise<void> {
  const responsePromise = page.waitForResponse(response => response.url().includes(dashboardUrlPart));
  await openDetailsTab(page, tab);
  await responsePromise;
  const charts = page.getByTestId('metrics-chart');
  await expect(charts.first()).toBeVisible();
  const count = await charts.count();
  for (let i = 0; i < count; i++) {
    await expect(charts.nth(i)).toContainText('No data available');
  }
}
