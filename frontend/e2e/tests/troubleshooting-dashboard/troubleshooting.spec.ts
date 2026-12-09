import { expect, type Page } from '@playwright/test';
import { test } from '../../fixtures/kialiFixtures';
import { mockAiDashboardApis, mockTroubleshootingEnabled, mockTroubleshootingScan } from '../../utils/aiChatbotHelpers';
import { expectPathname, gotoConsolePage } from '../../utils/navigation';
import { troubleshootingDashboardOnly } from '../../utils/suite-tags';

async function openTroubleshootingPage(page: Page): Promise<void> {
  await page.evaluate(() => window.sessionStorage.removeItem('kiali-troubleshooting-hidden-rules'));
  const scanPromise = page.waitForResponse(
    res => res.url().includes('/api/ai/troubleshooting') && res.request().method() === 'POST'
  );
  await gotoConsolePage(page, 'troubleshooting', {}, { waitForLoad: false });
  await scanPromise;
  await expect(page.getByTestId('troubleshooting-page')).toBeVisible();
  await expect(page.getByTestId('ai-troubleshooting')).toBeVisible();
}

test.describe('Kiali Troubleshooting Dashboard', () => {
  test.beforeEach(async ({ page, overviewPage }) => {
    await mockTroubleshootingScan(page);
    await overviewPage.open();
  });

  test('The Troubleshooting page displays detected problems', troubleshootingDashboardOnly, async ({ page }) => {
    await openTroubleshootingPage(page);
    const list = page.getByTestId('ai-troubleshooting');
    await expect(list.locator('tbody tr')).toHaveCount(4);
    await expect(list).toContainText('High HTTP 5xx error rate');
    await expect(list).toContainText('Workload kiali-traffic-generator is misconfigured');
    await expect(list).toContainText('Prometheus is down');
    await expect(list).toContainText('VirtualService reviews is invalid');
  });

  test(
    'Resource column links navigate to affected resources and Istio checks open in Details',
    troubleshootingDashboardOnly,
    async ({ page }) => {
      await openTroubleshootingPage(page);

      const expectResourceLink = async (label: string, expectedHref: string): Promise<void> => {
        const link = page
          .locator(
            '[data-test="ai-troubleshooting"] td[data-label="Resource"] a, [data-test="ai-troubleshooting"] td[data-label="Resource"] button'
          )
          .filter({ hasText: label })
          .first();
        await expect(link).toBeVisible();
        const actualHref = (await link.getAttribute('href')) ?? (await link.getAttribute('data-href')) ?? '';
        expect(actualHref).toContain(expectedHref);
      };

      await expectResourceLink('productpage', '/namespaces/bookinfo/services/productpage');
      await expectResourceLink('kiali-traffic-generator', '/namespaces/bookinfo/workloads/kiali-traffic-generator');
      await expectResourceLink('Prometheus', '/mesh?meshKiali=true');
      await expectResourceLink('reviews', '/namespaces/bookinfo/istio/networking.istio.io/v1/VirtualService/reviews');

      await page
        .locator('[data-test="ai-troubleshooting"] tbody tr', { hasText: 'VirtualService reviews is invalid' })
        .getByTestId('troubleshooting-list-details')
        .click();
      await expect(page.getByTestId('ai-troubleshooting-check')).toContainText('KIA1107');
      await expect(
        page.getByTestId('ai-troubleshooting-check').getByTestId('ai-troubleshooting-fix-with-ai')
      ).toHaveCount(0);
    }
  );

  test(
    'Hiding and unhiding a troubleshooting problem moves it between visible and hidden views',
    troubleshootingDashboardOnly,
    async ({ page }) => {
      await openTroubleshootingPage(page);

      await page
        .locator('[data-test="ai-troubleshooting"] tbody tr')
        .first()
        .getByRole('button', { name: 'Kebab toggle' })
        .click();
      await page.getByRole('menuitem', { name: 'Hide this problem' }).click();
      await expect(page.getByTestId('troubleshooting-active-hide-rules')).toBeVisible();
      await expect(page.locator('[data-test="ai-troubleshooting"] tbody tr')).toHaveCount(3);

      await page.locator('label[for="troubleshooting-list-show-ignored"]').click();
      await expect(page.locator('[data-test="ai-troubleshooting"] tbody tr')).toHaveCount(1);
      await page
        .locator('[data-test="ai-troubleshooting"] tbody tr')
        .first()
        .getByRole('button', { name: 'Kebab toggle' })
        .click();
      await page.getByRole('menuitem', { name: 'Unhide this problem' }).click();
      await expect(page.getByTestId('troubleshooting-active-hide-rules')).toHaveCount(0);
    }
  );

  test(
    'Hide selector hides problems by namespace and Unhide all restores them',
    troubleshootingDashboardOnly,
    async ({ page }) => {
      await openTroubleshootingPage(page);

      await page.getByTestId('troubleshooting-hide-kind-toggle').click();
      await page.getByTestId('troubleshooting-hide-kind-namespace').click();
      await page.getByTestId('troubleshooting-hide-selector').locator('input').click();
      await page.getByTestId('troubleshooting-hide-ns-option-bookinfo').click();

      await expect(page.getByTestId('troubleshooting-active-hide-rules')).toContainText('Namespace: bookinfo');
      // Only the non-namespaced Prometheus problem remains visible.
      await expect(page.locator('[data-test="ai-troubleshooting"] tbody tr')).toHaveCount(1);
      await expect(page.getByTestId('ai-troubleshooting')).toContainText('Prometheus is down');

      await page.getByTestId('troubleshooting-active-hide-rules').getByRole('button', { name: 'Unhide all' }).click();
      await expect(page.getByTestId('troubleshooting-active-hide-rules')).toHaveCount(0);
      await expect(page.locator('[data-test="ai-troubleshooting"] tbody tr')).toHaveCount(4);
    }
  );

  test(
    'Filtering by Severity narrows detected troubleshooting problems',
    troubleshootingDashboardOnly,
    async ({ page }) => {
      await openTroubleshootingPage(page);

      await page.getByTestId('filter-type-toggle').click();
      await page.getByTestId('filter-type-select').getByRole('option', { name: 'Severity', exact: true }).click();
      await page.getByTestId('filter-value-toggle').click();
      await page.getByTestId('filter-value-select').getByRole('option', { name: 'Critical', exact: true }).click();

      const rows = page.locator('[data-test="ai-troubleshooting"] tbody tr');
      await expect(rows).toHaveCount(2);
      await expect(page.getByTestId('ai-troubleshooting')).toContainText('High HTTP 5xx error rate');
      await expect(page.getByTestId('ai-troubleshooting')).toContainText('Prometheus is down');
    }
  );

  test(
    'Troubleshooting menu and Overview card are always available',
    troubleshootingDashboardOnly,
    async ({ page }) => {
      await openTroubleshootingPage(page);
      await expect(page.locator('#troubleshooting')).toBeVisible();
      await expect(page.locator('#troubleshooting')).toContainText('Troubleshooting');

      await gotoConsolePage(page, 'overview');
      await expect(page.getByTestId('overview-troubleshooting-card')).toBeVisible();
      await expect(page.getByTestId('overview-troubleshooting-critical')).toContainText('2');
      await expect(page.getByTestId('overview-troubleshooting-warning')).toContainText('2');

      await page.getByTestId('overview-troubleshooting-view-link').click();
      await expectPathname(page, /\/(console|ossmconsole)\/troubleshooting$/);
    }
  );

  test(
    'Overview top-row card spans shrink when Troubleshooting is enabled',
    troubleshootingDashboardOnly,
    async ({ page, overviewPage }) => {
      await mockTroubleshootingEnabled(page, true);
      await overviewPage.open();

      await expect(page.locator('#troubleshooting')).toBeVisible();
      await overviewPage.expectTopRowSpansWithTroubleshooting();
    }
  );

  test(
    'Overview top-row card spans restore when Troubleshooting is disabled',
    troubleshootingDashboardOnly,
    async ({ page, overviewPage }) => {
      await mockTroubleshootingEnabled(page, false);
      await overviewPage.open();

      await expect(page.locator('#troubleshooting')).toHaveCount(0);
      await overviewPage.expectTopRowSpansWithoutTroubleshooting();
    }
  );

  test('Notification center does not show troubleshooting problems', troubleshootingDashboardOnly, async ({ page }) => {
    await openTroubleshootingPage(page);
    await page.getByTestId('notifications-badge').first().click();
    await expect(page.locator('.pf-v6-c-page__drawer > .pf-v6-c-drawer')).toHaveClass(/pf-m-expanded/);
    await expect(page.getByTestId('troubleshooting-notification-section')).toHaveCount(0);
    await expect(page.getByTestId('troubleshooting-notification-link')).toHaveCount(0);
    await expect(page.getByTestId('notifications-ai-icon')).toHaveCount(0);
    await expect(page.getByTestId('notifications-troubleshooting-icon')).toHaveCount(0);
  });

  test(
    'Troubleshooting works independently when AI is disabled and omits Fix it with AI',
    troubleshootingDashboardOnly,
    async ({ page }) => {
      await mockAiDashboardApis(page, {
        aiEnabled: false,
        chatAllowed: false,
        chatEnabled: false,
        consumptionAllowed: false,
        consumptionEnabled: false
      });

      await openTroubleshootingPage(page);
      await expect(page.getByTestId('ai-troubleshooting')).toContainText('High HTTP 5xx error rate');
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai')).toHaveCount(0);
    }
  );
});
