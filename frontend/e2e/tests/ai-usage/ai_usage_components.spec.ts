import { expect } from '@playwright/test';
import { test } from '../../fixtures/kialiFixtures';
import { mockAiDashboardApis, type AiUsageApiCapture } from '../../utils/aiChatbotHelpers';
import { gotoConsolePage } from '../../utils/navigation';
import { aiUsageOnly } from '../../utils/suite-tags';

test.describe('AI Usage components and dashboards', () => {
  test(
    'User AI Usage modal renders budget bullets, session table, charts, and updates on Tokens/Cost and request filter changes',
    aiUsageOnly,
    async ({ page }) => {
      const capture: AiUsageApiCapture = { clusterRequests: [], userRequests: [] };
      await mockAiDashboardApis(
        page,
        {
          aiEnabled: true,
          chatAllowed: true,
          chatEnabled: true,
          consumptionAllowed: true,
          consumptionEnabled: true
        },
        { capture, populatedUsage: true }
      );

      const configPromise = page.waitForResponse(res => res.url().includes('/api/config'));
      await gotoConsolePage(page, 'overview', {}, { waitForLoad: false });
      await configPromise;

      const userUsagePromise = page.waitForResponse(res => res.url().includes('/api/ai/usage/user'));
      await page.locator('[data-test="user-dropdown"]').getByRole('button').click();
      await page.getByTestId('ai-usage').click();
      await userUsagePromise;

      const modal = page.getByTestId('ai-usage-modal');
      await expect(modal).toBeVisible();

      // Budget bullet cards
      await expect(modal.getByTestId('ai-usage-budget')).toBeVisible();
      await expect(modal.getByTestId('remaining-cost-bullet-value')).toContainText('12.5 USD');
      await expect(modal.getByTestId('remaining-tokens-bullet-value')).toContainText('1.35 M');

      // Current session summary + table
      await expect(modal.getByTestId('ai-usage-session-grid')).toContainText('gpt-4o');
      await expect(modal.getByTestId('ai-usage-session-grid')).toContainText('openai');
      await expect(modal.getByTestId('current-week-threshold-chart')).toBeVisible();

      // Historic user charts
      await expect(modal.getByTestId('ai-user-metrics-charts')).toBeVisible();
      await expect(modal.getByTestId('ai-usage-by-provider-chart')).toBeVisible();
      await expect(modal.getByTestId('ai-usage-line-chart')).toBeVisible();
      await expect(modal.getByTestId('ai-weekly-budget-chart')).toBeVisible();

      // Switch Tokens <-> Cost
      await modal.getByTestId('ai-usage-tokens-cost-toggle').getByRole('button', { name: 'Cost' }).click();
      await expect(modal.getByTestId('ai-usage-by-provider-chart')).toContainText('Cost');

      // Filter by request kind -> triggers /api/ai/usage/user?request=troubleshooting
      const filteredPromise = page.waitForResponse(
        res => res.url().includes('/api/ai/usage/user') && res.url().includes('request=troubleshooting')
      );
      await modal.locator('#ai-usage-request-kind-toggle').click();
      await page.getByRole('option', { name: 'Troubleshooting', exact: true }).click();
      await filteredPromise;

      await expect(modal.getByTestId('ai-usage-session-grid')).toContainText('Troubleshooting');
      expect(capture.userRequests.some(r => r.request === 'troubleshooting')).toBe(true);
    }
  );

  test(
    'Kiali workload AI Usage tab renders cluster KPIs, chart, top tables, and updates on filter and metric toggles',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      const capture: AiUsageApiCapture = { clusterRequests: [], userRequests: [] };
      await mockAiDashboardApis(
        page,
        {
          aiEnabled: true,
          chatAllowed: true,
          chatEnabled: true,
          consumptionAllowed: true,
          consumptionEnabled: true
        },
        { capture, populatedUsage: true }
      );

      const clusterUsagePromise = page.waitForResponse(
        res => res.url().includes('/api/ai/usage') && !res.url().includes('/api/ai/usage/user')
      );
      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      await clusterUsagePromise;

      // KPI cards + time-series chart + top models & users tables
      await expect(page.locator('#kpi-total')).toBeVisible();
      await expect(page.locator('#kpi-openai')).toBeVisible();
      await expect(page.locator('#kpi-google')).toBeVisible();
      await expect(page.getByTestId('ai-usage-dashboard-chart').locator('svg').first()).toBeVisible();

      await expect(page.getByRole('heading', { name: 'Top 5 Consumed Models' })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Top 5 Consumed Users' })).toBeVisible();
      await expect(page.getByRole('grid', { name: 'Top consumed models' })).toContainText('openai/gpt-4o');
      await expect(page.getByRole('grid', { name: 'Top consumed models' })).toContainText('google/gemini-2.5-flash');
      await expect(page.getByRole('grid', { name: 'Top consumed users' })).toContainText('alice');
      await expect(page.getByRole('grid', { name: 'Top consumed users' })).toContainText('bob');

      // Default mode is Cost; toggle to Tokens and verify table header updates
      await expect(page.getByRole('grid', { name: 'Top consumed models' })).toContainText('Cost');
      await page.getByTestId('ai-usage-dashboard-tokens-cost-toggle').getByRole('button', { name: 'Tokens' }).click();
      await expect(page.getByRole('grid', { name: 'Top consumed models' })).toContainText('Tokens (M)');

      // Request kind dropdown
      const requestPromise = page.waitForResponse(
        res =>
          res.url().includes('/api/ai/usage') &&
          !res.url().includes('/api/ai/usage/user') &&
          res.url().includes('request=troubleshooting')
      );
      await page.locator('#ai-consumption-request-kind-toggle').click();
      await page.getByRole('option', { name: 'Troubleshooting', exact: true }).click();
      await requestPromise;

      // Aggregation window dropdown (Weekly -> Monthly)
      const monthlyPromise = page.waitForResponse(
        res =>
          res.url().includes('/api/ai/usage') &&
          !res.url().includes('/api/ai/usage/user') &&
          res.url().includes('window=monthly')
      );
      await page.locator('#ai-usage-dashboard-window-dd-toggle').click();
      await page.getByRole('option', { name: 'Monthly', exact: true }).click();
      await monthlyPromise;

      // Top limit dropdown (5 -> 10)
      const limitPromise = page.waitForResponse(
        res =>
          res.url().includes('/api/ai/usage') &&
          !res.url().includes('/api/ai/usage/user') &&
          res.url().includes('limit=10')
      );
      await page.locator('#ai-usage-dashboard-limit-dd-toggle').click();
      await page.getByRole('option', { name: '10', exact: true }).click();
      await limitPromise;

      await expect(page.getByRole('heading', { name: 'Top 10 Consumed Models' })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Top 10 Consumed Users' })).toBeVisible();
      expect(capture.clusterRequests.some(r => r.request === 'troubleshooting')).toBe(true);
      expect(capture.clusterRequests.some(r => r.window === 'monthly')).toBe(true);
      expect(capture.clusterRequests.some(r => r.limit === '10')).toBe(true);
    }
  );
});
