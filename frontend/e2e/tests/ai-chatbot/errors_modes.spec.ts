import { expect } from '@playwright/test';
import { test } from '../../fixtures/kialiFixtures';
import {
  mockChatAiResponse,
  mockChatAiServerError,
  mockChatAiStreamError,
  waitForChatAiPost,
  type ChatRequestCapture
} from '../../utils/aiChatbotHelpers';
import { mockPayload } from '../../utils/aiChatbotMocks';
import { aiChatbotOnly } from '../../utils/suite-tags';

test.describe('AI chatbot errors and interaction modes', () => {
  test.beforeEach(async ({ overviewPage }) => {
    await overviewPage.open();
  });

  test(
    'The AI chatbot shows a danger error alert when the backend returns a server error',
    aiChatbotOnly,
    async ({ page, aiChatbotPage }) => {
      await aiChatbotPage.open();
      await mockChatAiServerError(page);
      const responsePromise = waitForChatAiPost(page);
      await aiChatbotPage.messageInput().fill('What is the mesh status?');
      await aiChatbotPage.sendButton().click();
      await responsePromise;
      await aiChatbotPage.expectDangerErrorAlert();
    }
  );

  test(
    'The AI chatbot shows a danger error alert when the stream contains an error event',
    aiChatbotOnly,
    async ({ page, aiChatbotPage }) => {
      await aiChatbotPage.open();
      await mockChatAiStreamError(page, 'Connection refused by LLM provider');
      const responsePromise = waitForChatAiPost(page);
      await aiChatbotPage.messageInput().fill('What is the mesh status?');
      await aiChatbotPage.sendButton().click();
      await responsePromise;
      await aiChatbotPage.expectDangerErrorAlert();
    }
  );

  test('The AI chatbot defaults to ask mode', aiChatbotOnly, async ({ aiChatbotPage }) => {
    await aiChatbotPage.open();
    await aiChatbotPage.expectInteractionMode('ask');
    await aiChatbotPage.expectMessagePlaceholder('Ask a question...');
  });

  test('The user can switch from ask mode to troubleshoot mode', aiChatbotOnly, async ({ aiChatbotPage }) => {
    await aiChatbotPage.open();
    await aiChatbotPage.expectInteractionMode('ask');
    await aiChatbotPage.selectInteractionMode('troubleshoot');
    await aiChatbotPage.expectInteractionMode('troubleshoot');
    await aiChatbotPage.expectMessagePlaceholder('Describe the issue...');
  });

  test('The user can switch from troubleshoot mode to ask mode', aiChatbotOnly, async ({ aiChatbotPage }) => {
    await aiChatbotPage.open();
    await aiChatbotPage.selectInteractionMode('troubleshoot');
    await aiChatbotPage.expectInteractionMode('troubleshoot');
    await aiChatbotPage.selectInteractionMode('ask');
    await aiChatbotPage.expectInteractionMode('ask');
    await aiChatbotPage.expectMessagePlaceholder('Ask a question...');
  });

  test('The interaction mode is sent with chat requests', aiChatbotOnly, async ({ aiChatbotPage }) => {
    await aiChatbotPage.open();
    await aiChatbotPage.selectInteractionMode('troubleshoot');
    const capture: ChatRequestCapture = {};
    await aiChatbotPage.sendMessage('What is wrong with my services?', mockPayload, { capture });
    await aiChatbotPage.expectAnswerContains('Of course.');
    expect(capture.body?.interaction_mode).toBe('troubleshoot');
  });

  test(
    'The interaction mode persists after closing and reopening the chatbot',
    aiChatbotOnly,
    async ({ aiChatbotPage }) => {
      await aiChatbotPage.open();
      await aiChatbotPage.selectInteractionMode('troubleshoot');
      await aiChatbotPage.expectInteractionMode('troubleshoot');
      await aiChatbotPage.clickToggle();
      await aiChatbotPage.expectClosed();
      await aiChatbotPage.clickToggle();
      await aiChatbotPage.expectOpen();
      await aiChatbotPage.expectInteractionMode('troubleshoot');
      await aiChatbotPage.expectMessagePlaceholder('Describe the issue...');
    }
  );

  test('The troubleshoot mode switch is available in the chatbot', aiChatbotOnly, async ({ aiChatbotPage }) => {
    await aiChatbotPage.open();
    await aiChatbotPage.expectTroubleshootModeSwitchVisible();
  });

  test(
    'Switching interaction mode during an active conversation resets the chat and shows a mode divider',
    aiChatbotOnly,
    async ({ page, aiChatbotPage }) => {
      await aiChatbotPage.open();
      await aiChatbotPage.sendMessage('Hello, this is a test message');
      await aiChatbotPage.expectAnswerContains('Of course.');
      await aiChatbotPage.selectInteractionMode('troubleshoot');
      await aiChatbotPage.expectInteractionMode('troubleshoot');
      await aiChatbotPage.expectNotContainText('Of course.');
      await aiChatbotPage.expectModeDivider('troubleshoot');

      const capture: ChatRequestCapture = {};
      await mockChatAiResponse(page, mockPayload, { capture });
      const responsePromise = waitForChatAiPost(page);
      await aiChatbotPage.messageInput().fill('fresh troubleshoot start');
      await aiChatbotPage.sendButton().click();
      await responsePromise;
      expect(capture.body?.conversation_id ?? '').toBe('');
      expect(capture.body?.interaction_mode).toBe('troubleshoot');
    }
  );
});
