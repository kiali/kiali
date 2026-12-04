import { expect, type Page } from '@playwright/test';
import { test } from '../../fixtures/kialiFixtures';
import { mockAiDashboardApis, type AiDashboardFeatureFlags } from '../../utils/aiChatbotHelpers';
import { gotoConsolePage } from '../../utils/navigation';
import { aiUsageOnly } from '../../utils/suite-tags';

async function loadWithFlags(page: Page, flags: AiDashboardFeatureFlags): Promise<void> {
  await mockAiDashboardApis(page, flags);
  const configPromise = page.waitForResponse(res => res.url().includes('/api/config'));
  await gotoConsolePage(page, 'overview', {}, { waitForLoad: false });
  await configPromise;
}

async function openUserDropdown(page: Page): Promise<void> {
  await page.locator('[data-test="user-dropdown"]').getByRole('button').click();
}

async function openUserAiUsageModal(page: Page): Promise<void> {
  await openUserDropdown(page);
  await page.getByTestId('ai-usage').click();
  await expect(page.getByTestId('ai-usage-modal')).toBeVisible();
  await expect(page.getByTestId('ai-usage-page')).toBeVisible();
}

async function visitTroubleshooting(page: Page): Promise<void> {
  const scanPromise = page.waitForResponse(
    res => res.url().includes('/api/ai/troubleshooting') && res.request().method() === 'POST'
  );
  await gotoConsolePage(page, 'troubleshooting', {}, { waitForLoad: false });
  await scanPromise;
  await expect(page.getByTestId('troubleshooting-page')).toBeVisible();
  await expect(page.getByTestId('ai-troubleshooting')).toBeVisible();
}

test.describe('AI Usage feature flags and access control', () => {
  test(
    'AI disabled hides User Dropdown AI Usage, Kiali workload AI Usage tab, chatbot, and Fix it with AI',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: false,
        chatAllowed: false,
        chatEnabled: false,
        consumptionAllowed: false,
        consumptionEnabled: false
      });

      await openUserDropdown(page);
      await expect(page.getByTestId('ai-usage')).toHaveCount(0);
      await page.keyboard.press('Escape');

      await expect(page.getByTestId('ai-chatbot-toggle')).toHaveCount(0);
      await expect(page.locator('#troubleshooting')).toBeVisible();
      await expect(page.getByTestId('notifications-ai-icon')).toHaveCount(0);

      await workloadDetailsPage.open('istio-system', 'kiali');
      await expect(page.locator('#basic-tabs').getByRole('tab', { name: 'AI Usage', exact: true })).toHaveCount(0);

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai')).toHaveCount(0);
    }
  );

  test(
    'AI enabled alone shows User Dropdown AI Usage without metrics, hides Kiali workload tab, and hides chatbot',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: false,
        chatEnabled: false,
        consumptionAllowed: false,
        consumptionEnabled: false
      });

      await expect(page.getByTestId('ai-chatbot-toggle')).toHaveCount(0);

      await openUserAiUsageModal(page);
      await expect(page.getByText('Current session')).toBeVisible();
      await expect(page.getByText('Current week usage')).toHaveCount(0);
      await expect(page.getByTestId('ai-usage-chart-toolbar')).toHaveCount(0);

      await workloadDetailsPage.open('istio-system', 'kiali');
      await expect(page.locator('#basic-tabs').getByRole('tab', { name: 'AI Usage', exact: true })).toHaveCount(0);

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai')).toHaveCount(0);
    }
  );

  test(
    'Consumption enabled and allowed shows enabled AI Usage tab on the Kiali workload',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: false,
        chatEnabled: false,
        consumptionAllowed: true,
        consumptionEnabled: true
      });

      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      const aiUsageTab = page.locator('#basic-tabs').getByRole('tab', { name: 'AI Usage', exact: true });
      await expect(aiUsageTab).toBeVisible();
      await expect(aiUsageTab).not.toHaveAttribute('aria-disabled', 'true');
      await expect(page.getByTestId('ai-usage-dashboard-tokens-cost-toggle')).toBeVisible();
    }
  );

  test(
    'Consumption enabled but not allowed keeps the Kiali workload AI Usage tab visible and disabled',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: false,
        chatEnabled: false,
        consumptionAllowed: false,
        consumptionEnabled: true
      });

      await workloadDetailsPage.open('istio-system', 'kiali');
      const aiUsageTab = page.locator('#basic-tabs').getByRole('tab', { name: 'AI Usage', exact: true });
      await expect(aiUsageTab).toBeVisible();
      await expect(aiUsageTab).toHaveAttribute('aria-disabled', 'true');
      await aiUsageTab.hover();
      await expect(page.getByRole('tooltip')).toContainText('AI Usage is not allowed for this user');
      await expect(page.getByTestId('ai-usage-dashboard-tokens-cost-toggle')).toHaveCount(0);
    }
  );

  test(
    'Chat enabled and allowed shows User Dropdown AI Usage modal with Current session and active Fix it with AI',
    aiUsageOnly,
    async ({ page }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: true,
        chatEnabled: true,
        consumptionAllowed: false,
        consumptionEnabled: false
      });

      await expect(page.getByTestId('ai-chatbot-toggle')).toBeVisible();

      await openUserAiUsageModal(page);
      await expect(page.getByText('Current session')).toBeVisible();
      await expect(page.getByText('Current week usage')).toHaveCount(0);
      await expect(page.getByTestId('ai-usage-chart-toolbar')).toHaveCount(0);
      await expect(page.getByTestId('ai-usage-chat-disabled')).toHaveCount(0);

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai').first()).toBeEnabled();
    }
  );

  test(
    'Chat enabled but not allowed disables chat controls and shows session disabled state in AI Usage modal',
    aiUsageOnly,
    async ({ page, aiChatbotPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: false,
        chatEnabled: true,
        consumptionAllowed: false,
        consumptionEnabled: false
      });

      await aiChatbotPage.expectToggleVisible();
      await aiChatbotPage.toggle().hover();
      await expect(page.locator('.pf-v6-c-tooltip__content')).toContainText('Chatbot is not allowed for this user');

      await openUserAiUsageModal(page);
      await expect(page.getByTestId('ai-usage-chat-disabled')).toContainText('Chat disabled (current session)');
      await expect(page.getByRole('heading', { name: 'Current session', exact: true })).toBeVisible();
      await expect(page.getByText('Current week usage')).toHaveCount(0);
      await expect(page.getByTestId('ai-usage-chart-toolbar')).toHaveCount(0);

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai').first()).toBeDisabled();
    }
  );

  test(
    'All AI features enabled and allowed shows full AI Usage modal and enabled Kiali workload AI Usage tab',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: true,
        chatEnabled: true,
        consumptionAllowed: true,
        consumptionEnabled: true
      });

      await expect(page.getByTestId('ai-chatbot-toggle')).toBeVisible();

      await openUserAiUsageModal(page);
      await expect(page.getByText('Current session')).toBeVisible();
      await expect(page.getByText('Current week usage')).toBeVisible();
      await expect(page.getByTestId('ai-usage-chart-toolbar')).toBeVisible();
      await expect(page.getByTestId('ai-usage-chat-disabled')).toHaveCount(0);

      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      const aiUsageTab = page.locator('#basic-tabs').getByRole('tab', { name: 'AI Usage', exact: true });
      await expect(aiUsageTab).toBeVisible();
      await expect(aiUsageTab).not.toHaveAttribute('aria-disabled', 'true');
      await expect(page.getByTestId('ai-usage-dashboard-tokens-cost-toggle')).toBeVisible();

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai').first()).toBeEnabled();
    }
  );

  test(
    'Chat not allowed still shows historic User Usage in modal when consumption is enabled',
    aiUsageOnly,
    async ({ page, aiChatbotPage, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: false,
        chatEnabled: true,
        consumptionAllowed: true,
        consumptionEnabled: true
      });

      await aiChatbotPage.expectToggleVisible();
      await aiChatbotPage.toggle().hover();
      await expect(page.locator('.pf-v6-c-tooltip__content')).toContainText('Chatbot is not allowed for this user');

      await openUserAiUsageModal(page);
      await expect(page.getByTestId('ai-usage-chat-disabled')).toContainText('Chat disabled (current session)');
      await expect(page.getByText('Current week usage')).toBeVisible();
      await expect(page.getByTestId('ai-usage-chart-toolbar')).toBeVisible();

      await workloadDetailsPage.open('istio-system', 'kiali', { tab: 'ai_usage' });
      await expect(page.getByTestId('ai-usage-dashboard-tokens-cost-toggle')).toBeVisible();

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai').first()).toBeDisabled();
    }
  );

  test(
    'Chat allowed with consumption not allowed shows User Usage historic in modal and disabled Kiali workload AI Usage tab',
    aiUsageOnly,
    async ({ page, workloadDetailsPage }) => {
      await loadWithFlags(page, {
        aiEnabled: true,
        chatAllowed: true,
        chatEnabled: true,
        consumptionAllowed: false,
        consumptionEnabled: true
      });

      await openUserAiUsageModal(page);
      await expect(page.getByText('Current session')).toBeVisible();
      await expect(page.getByText('Current week usage')).toBeVisible();
      await expect(page.getByTestId('ai-usage-chart-toolbar')).toBeVisible();
      await expect(page.getByTestId('ai-usage-chat-disabled')).toHaveCount(0);

      await workloadDetailsPage.open('istio-system', 'kiali');
      const aiUsageTab = page.locator('#basic-tabs').getByRole('tab', { name: 'AI Usage', exact: true });
      await expect(aiUsageTab).toBeVisible();
      await expect(aiUsageTab).toHaveAttribute('aria-disabled', 'true');

      await visitTroubleshooting(page);
      await expect(page.getByTestId('ai-troubleshooting-fix-with-ai').first()).toBeEnabled();
    }
  );
});
