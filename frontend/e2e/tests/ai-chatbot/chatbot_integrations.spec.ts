import { expect, type Page } from '@playwright/test';
import { test } from '../../fixtures/kialiFixtures';
import {
  mockChatAiResponse,
  mockTroubleshootingScan,
  waitForChatAiPost,
  type ChatRequestCapture
} from '../../utils/aiChatbotHelpers';
import { mockPayload } from '../../utils/aiChatbotMocks';
import { gotoConsolePage } from '../../utils/navigation';
import { aiChatbotOnly } from '../../utils/suite-tags';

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

test.describe('AI chatbot integrations with Troubleshooting and Notifications', () => {
  test.beforeEach(async ({ page, overviewPage }) => {
    await mockTroubleshootingScan(page);
    await overviewPage.open();
  });

  test(
    'Clicking Fix it with AI on a troubleshooting subproblem opens the chatbot in troubleshoot mode and sends the analysis',
    aiChatbotOnly,
    async ({ page, aiChatbotPage }) => {
      await openTroubleshootingPage(page);

      const capture: ChatRequestCapture = {};
      await mockChatAiResponse(page, mockPayload, { capture });

      const fixButton = page
        .locator('[data-test="ai-troubleshooting"] tbody tr', { hasText: 'High HTTP 5xx error rate' })
        .getByTestId('ai-troubleshooting-fix-with-ai');
      await expect(fixButton).toBeEnabled();
      await fixButton.click();

      await aiChatbotPage.expectOpen();
      const confirmCard = aiChatbotPage.chatbotVisible().getByTestId('chatbot-troubleshoot-confirm');
      await expect(confirmCard).toBeVisible();
      await expect(confirmCard).toContainText(
        'We are going to analyze the issue and make a proposal to fix [sp-001] High HTTP 5xx error rate: Service: bookinfo/productpage. Nothing will be changed without your approval.'
      );

      const responsePromise = waitForChatAiPost(page);
      await confirmCard.getByRole('button', { name: 'Start' }).click();
      await responsePromise;

      expect(capture.body?.interaction_mode).toBe('troubleshoot');
      expect(capture.body?.query).toContain('Why is productpage returning 5xx errors?');
      await aiChatbotPage.expectInteractionMode('troubleshoot');
      await aiChatbotPage.expectAnswerContains('Starting the investigation...');
      await aiChatbotPage.expectAnswerContains('Of course.');
    }
  );

  test('The notification drawer closes when the AI chatbot opens', aiChatbotOnly, async ({ page, aiChatbotPage }) => {
    await page.getByTestId('notifications-badge').first().click();
    const notificationsHeading = page.getByRole('heading', { name: 'Notifications', exact: true });
    await expect(notificationsHeading).toBeVisible();

    await aiChatbotPage.clickToggle();
    await aiChatbotPage.expectOpen();
    await expect(notificationsHeading).toHaveCount(0);
  });
});
