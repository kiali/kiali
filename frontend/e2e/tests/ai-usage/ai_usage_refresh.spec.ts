import { expect, type Page } from '@playwright/test';
import { test } from '../../fixtures/kialiFixtures';
import { mockPayload } from '../../utils/aiChatbotMocks';
import {
  mockAiDashboardApis,
  mockChatAiResponse,
  waitForChatAiPost,
  type AiDashboardFeatureFlags,
  type AiUsageApiCapture
} from '../../utils/aiChatbotHelpers';
import { gotoConsolePage } from '../../utils/navigation';
import { aiUsageOnly } from '../../utils/suite-tags';

const allEnabled: AiDashboardFeatureFlags = {
  aiEnabled: true,
  chatAllowed: true,
  chatEnabled: true,
  consumptionAllowed: true,
  consumptionEnabled: true
};

// The victory sparkline painted in the KPI card body covers the full-card label
// overlay that carries the selection handler, so only the header band toggles it.
const kpiHeaderClick = { position: { x: 30, y: 20 } };

async function loadOverview(page: Page): Promise<void> {
  const configPromise = page.waitForResponse(res => res.url().includes('/api/config'));
  await gotoConsolePage(page, 'overview', {}, { waitForLoad: false });
  await configPromise;
}

test.describe('AI Usage refresh and drill-down', () => {
  test(
    'Chat AI response refreshes session usage stats in the User AI Usage modal',
    aiUsageOnly,
    async ({ page, aiChatbotPage }) => {
      const capture: AiUsageApiCapture = { clusterRequests: [], userRequests: [] };
      await mockAiDashboardApis(page, allEnabled, { capture, populatedUsage: true });
      await loadOverview(page);

      // The drawer sits behind the modal overlay, so a chat cannot be sent while
      // the modal is open. Open the modal while a slow response is still streaming:
      // the stream-completion event must then refresh the session stats.
      await aiChatbotPage.open();
      await mockChatAiResponse(page, mockPayload, { fulfillDelayMs: 5_000 });
      const chatPromise = waitForChatAiPost(page);
      await aiChatbotPage.messageInput().fill('How is bookinfo?');
      await aiChatbotPage.sendButton().click();

      const userUsagePromise = page.waitForResponse(res => res.url().includes('/api/ai/usage/user'));
      await page.locator('[data-test="user-dropdown"]').getByRole('button').click();
      await page.getByTestId('ai-usage').click();
      await userUsagePromise;
      expect(capture.userRequests).toHaveLength(1);

      await chatPromise;
      await expect.poll(() => capture.userRequests.length, { timeout: 10_000 }).toBe(2);
      await expect(page.getByTestId('ai-usage-modal')).toContainText('Current session');
    }
  );

  test(
    'Chat AI response refreshes cluster usage stats on the Kiali workload AI Usage tab',
    aiUsageOnly,
    async ({ page, aiChatbotPage, workloadDetailsPage }) => {
      const capture: AiUsageApiCapture = { clusterRequests: [], userRequests: [] };
      await mockAiDashboardApis(page, allEnabled, { capture, populatedUsage: true });

      const clusterUsagePromise = page.waitForResponse(
        res => res.url().includes('/api/ai/usage') && !res.url().includes('/api/ai/usage/user')
      );
      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      await clusterUsagePromise;
      expect(capture.clusterRequests).toHaveLength(1);

      const refreshPromise = page.waitForResponse(
        res => res.url().includes('/api/ai/usage') && !res.url().includes('/api/ai/usage/user')
      );
      await aiChatbotPage.open();
      await aiChatbotPage.sendMessage('How is bookinfo?');
      await refreshPromise;

      expect(capture.clusterRequests).toHaveLength(2);
    }
  );

  test(
    'Provider KPI drill-down filters the dashboard chart to model-level series',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await mockAiDashboardApis(page, allEnabled, { populatedUsage: true });

      const clusterUsagePromise = page.waitForResponse(
        res => res.url().includes('/api/ai/usage') && !res.url().includes('/api/ai/usage/user')
      );
      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      await clusterUsagePromise;

      const chart = page.getByTestId('ai-usage-dashboard-chart');
      // 'All' mode: legend labels are provider/model.
      await expect(chart).toContainText('openai/gpt-4o');
      await expect(chart).toContainText('google/gemini-2.5-flash');
      await expect(page.locator('#kpi-total')).toHaveClass(/pf-m-selected/);

      // Select the openai provider: only its series remain, labeled by model.
      await page.locator('#kpi-openai').click(kpiHeaderClick);
      await expect(chart).toContainText('gpt-4o');
      await expect(chart).not.toContainText('google/');
      await expect(chart).not.toContainText('openai/');
      await expect(page.locator('#kpi-openai')).toHaveClass(/pf-m-selected/);
      await expect(page.locator('#kpi-total')).not.toHaveClass(/pf-m-selected/);

      // Deselecting the last provider resets to 'All'.
      await page.locator('#kpi-openai').click(kpiHeaderClick);
      await expect(chart).toContainText('google/gemini-2.5-flash');
      await expect(page.locator('#kpi-total')).toHaveClass(/pf-m-selected/);
    }
  );

  test(
    'Dashboard filter selections persist across metric, request kind, and window changes',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      const capture: AiUsageApiCapture = { clusterRequests: [], userRequests: [] };
      await mockAiDashboardApis(page, allEnabled, { capture, populatedUsage: true });

      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      await expect(page.getByTestId('ai-usage-dashboard-chart')).toContainText('openai/gpt-4o');

      // Request kind -> Troubleshooting (server reload).
      const troubleshootingPromise = page.waitForResponse(
        res =>
          res.url().includes('/api/ai/usage') &&
          !res.url().includes('/api/ai/usage/user') &&
          res.url().includes('request=troubleshooting')
      );
      await page.locator('#ai-consumption-request-kind-toggle').click();
      await page.getByRole('option', { name: 'Troubleshooting', exact: true }).click();
      await troubleshootingPromise;

      // Tokens/Cost is client-side only; the request kind selection must survive it.
      await page.getByTestId('ai-usage-dashboard-tokens-cost-toggle').getByRole('button', { name: 'Tokens' }).click();
      await expect(page.locator('#ai-consumption-request-kind-toggle')).toContainText('Troubleshooting');
      await expect(page.getByRole('grid', { name: 'Top consumed models' })).toContainText('Tokens (M)');

      // Provider drill-down filters the chart until the next data reload.
      await page.locator('#kpi-openai').click(kpiHeaderClick);
      await expect(page.getByTestId('ai-usage-dashboard-chart')).not.toContainText('google/');

      const monthlyPromise = page.waitForResponse(
        res =>
          res.url().includes('/api/ai/usage') &&
          !res.url().includes('/api/ai/usage/user') &&
          res.url().includes('window=monthly')
      );
      await page.locator('#ai-usage-dashboard-window-dd-toggle').click();
      await page.getByRole('option', { name: 'Monthly', exact: true }).click();
      await monthlyPromise;

      // Header filters live in dashboard state and survive the reload.
      await expect(page.locator('#ai-consumption-request-kind-toggle')).toContainText('Troubleshooting');
      const lastRequest = capture.clusterRequests.at(-1);
      expect(lastRequest?.request).toBe('troubleshooting');
      expect(lastRequest?.window).toBe('monthly');
    }
  );

  test(
    'From date range change reloads the dashboard with new range params',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      const capture: AiUsageApiCapture = { clusterRequests: [], userRequests: [] };
      await mockAiDashboardApis(page, allEnabled, { capture, populatedUsage: true });

      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      await expect(page.getByTestId('ai-usage-dashboard-chart')).toContainText('openai/gpt-4o');

      const initialFrom = capture.clusterRequests[0]?.from;
      expect(initialFrom).toBeTruthy();

      // Week labels are date-computed; the oldest option is deterministic and
      // guaranteed different from the default (4 weeks back).
      const rangePromise = page.waitForResponse(
        res => res.url().includes('/api/ai/usage') && !res.url().includes('/api/ai/usage/user')
      );
      await page.locator('#ai-usage-dashboard-from-dd-toggle').click();
      await page.getByRole('option').last().click();
      await rangePromise;

      expect(capture.clusterRequests.at(-1)?.from).not.toBe(initialFrom);
      expect(capture.clusterRequests.at(-1)?.from).toBeTruthy();
    }
  );
});
