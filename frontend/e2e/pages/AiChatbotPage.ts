import { expect, type Locator, type Page } from '@playwright/test';
import { BasePage } from './BasePage';
import {
  mockChatAiResponse,
  mockChatAiStreamNoEnd,
  waitForChatAiPost,
  type ChatRequestCapture
} from '../utils/aiChatbotHelpers';
import { mockPayload, SECOND_PROVIDER_NAME, type MockStreamPayload } from '../utils/aiChatbotMocks';
import { gotoConsolePage } from '../utils/navigation';
import { waitForLoadingComplete } from '../utils/transition';

export class AiChatbotPage extends BasePage {
  constructor(page: Page) {
    super(page);
  }

  chatbotVisible(): Locator {
    return this.page.locator('.pf-chatbot.pf-chatbot--visible');
  }

  chatbotHidden(): Locator {
    return this.page.locator('.pf-chatbot.pf-chatbot--hidden');
  }

  toggle(): Locator {
    return this.getBySel('ai-chatbot-toggle');
  }

  messageInput(): Locator {
    return this.page.locator('[data-testid="chatbot-message-bar-input"]');
  }

  sendButton(): Locator {
    return this.page.locator('.pf-chatbot__button--send');
  }

  stopButton(): Locator {
    return this.page.locator('.pf-chatbot__button--stop');
  }

  alwaysNavigateSwitch(): Locator {
    return this.aiSettingsMenu().getByTestId('chatbot-always-navigate');
  }

  aiSettingsButton(): Locator {
    return this.chatbotVisible().getByTestId('chatbot-ai-settings');
  }

  aiSettingsMenu(): Locator {
    return this.page.getByTestId('chatbot-ai-settings-menu');
  }

  newChatModal(): Locator {
    return this.getBySel('new-chat-modal');
  }

  toolModal(): Locator {
    return this.getBySel('ai-tool-modal');
  }

  yamlModal(): Locator {
    return this.page.locator('[data-ouia-component-id="chatbot-yaml-modal"]');
  }

  troubleshootModeSwitch(): Locator {
    return this.chatbotVisible().getByTestId('chatbot-troubleshoot-mode');
  }

  async expectToggleVisible(): Promise<void> {
    await expect(this.toggle()).toBeVisible();
  }

  async clickToggle(): Promise<void> {
    const drawerExpanded = await this.page.locator('.pf-v6-c-page__drawer > .pf-v6-c-drawer.pf-m-expanded').count();
    if (drawerExpanded > 0) {
      // Notification drawer covers the fixed toggle button; dispatch DOM click to test mutual exclusion.
      await this.toggle().dispatchEvent('click');
    } else {
      await this.toggle().click();
    }
  }

  async expectOpen(): Promise<void> {
    await expect(this.chatbotVisible()).toBeVisible();
  }

  async expectClosed(): Promise<void> {
    await expect(this.chatbotVisible()).toHaveCount(0);
  }

  async open(): Promise<void> {
    await this.clickToggle();
    await this.expectOpen();
  }

  async expectWelcomeMessage(): Promise<void> {
    await expect(this.chatbotVisible().locator('.pf-chatbot__title')).toContainText('Kiali Chat');
    await expect(this.chatbotVisible().getByTestId('chatbot-using-model')).toBeVisible();
    await expect(this.chatbotVisible()).not.toContainText('How may I help you today?');
    await expect(this.chatbotVisible().locator('.pf-chatbot__hello')).toHaveCount(0);
    await expect(this.chatbotVisible().locator('.pf-chatbot__question')).toHaveCount(0);
  }

  async ensureLightTheme(): Promise<void> {
    const html = this.page.locator('html');
    if (await html.evaluate(el => el.classList.contains('pf-v6-theme-dark'))) {
      await this.setColorSchemeViaPreferences('Light');
    }
    await expect(html).not.toHaveClass(/pf-v6-theme-dark/);
  }

  // The masthead theme toggle buttons were replaced by the Preferences modal
  // (user dropdown -> Preferences -> Color scheme).
  private async setColorSchemeViaPreferences(colorScheme: 'Dark' | 'Light'): Promise<void> {
    await this.page.locator('[data-test="user-dropdown"]').getByRole('button').click();
    await this.getBySel('preferences').click();
    const modal = this.getBySel('preferences-modal');
    await expect(modal).toBeVisible();
    await modal.locator('[data-test="color-scheme-select"]').click();
    // Options carry a description, so match on the label fragment rather than the full accessible name.
    await this.page.getByRole('option', { name: colorScheme }).click();
    await this.getBySel('preferences-close').click();
    await expect(modal).toHaveCount(0);
  }

  async switchToDarkTheme(): Promise<void> {
    await this.setColorSchemeViaPreferences('Dark');
    await expect(this.page.locator('html')).toHaveClass(/pf-v6-theme-dark/);
  }

  async switchToLightTheme(): Promise<void> {
    await this.setColorSchemeViaPreferences('Light');
    await expect(this.page.locator('html')).not.toHaveClass(/pf-v6-theme-dark/);
  }

  async expectLightThemeToggleIcon(): Promise<void> {
    await expect(this.getBySel('ai-chatbot-toggle-icon-light')).toBeVisible();
    await expect(this.getBySel('ai-chatbot-toggle-icon-dark')).toHaveCount(0);
  }

  async expectDarkThemeToggleIcon(): Promise<void> {
    await expect(this.getBySel('ai-chatbot-toggle-icon-dark')).toBeVisible();
    await expect(this.getBySel('ai-chatbot-toggle-icon-light')).toHaveCount(0);
  }

  async clickMinimize(): Promise<void> {
    await this.getBySel('chatbot-minimize').click();
  }

  async expectDisplayMode(mode: 'default' | 'docked' | 'drawer'): Promise<void> {
    await expect(this.page.locator(`.pf-chatbot.pf-chatbot--${mode}`)).toBeVisible();
  }

  async expectResizableInlineDrawer(): Promise<void> {
    const drawerPanel = this.getBySel('ai-chatbot-drawer');
    const drawer = drawerPanel.locator(
      'xpath=ancestor::div[contains(concat(" ", normalize-space(@class), " "), " pf-v6-c-drawer ")][1]'
    );
    await expect(drawer).toHaveClass(/pf-m-inline/);
    await expect(drawer).toHaveClass(/pf-m-expanded/);
    await expect(drawerPanel.locator('.pf-v6-c-drawer__splitter')).toBeAttached();
  }

  async sendMessage(
    message: string,
    payload: MockStreamPayload = mockPayload,
    options: { capture?: ChatRequestCapture } = {}
  ): Promise<void> {
    await mockChatAiResponse(this.page, payload, { capture: options.capture });
    const responsePromise = waitForChatAiPost(this.page);
    await this.messageInput().fill(message);
    await this.sendButton().click();
    await responsePromise;
  }

  async sendMessageStreamNoEnd(message: string, payload: MockStreamPayload): Promise<void> {
    await mockChatAiStreamNoEnd(this.page, payload);
    const responsePromise = waitForChatAiPost(this.page);
    await this.messageInput().fill(message);
    await this.sendButton().click();
    await responsePromise;
  }

  async expectAnswerContains(text: string): Promise<void> {
    await expect(this.chatbotVisible()).toContainText(text);
  }

  async expectNotContainText(text: string): Promise<void> {
    await expect(this.chatbotVisible()).not.toContainText(text);
  }

  async expectStopButtonVisible(): Promise<void> {
    await expect(this.stopButton()).toBeVisible();
  }

  async clickStop(): Promise<void> {
    await this.stopButton().click();
  }

  async expectCancelledAlert(): Promise<void> {
    await expect(this.chatbotVisible()).toContainText('Cancelled');
  }

  async expectSourcesCard(sourceCount: number): Promise<void> {
    await expect(this.page.locator('.pf-chatbot__source')).toContainText(`${sourceCount} sources`);
  }

  async openAiSettings(): Promise<void> {
    if ((await this.aiSettingsMenu().count()) === 0) {
      await this.aiSettingsButton().click();
      await expect(this.aiSettingsMenu()).toBeVisible();
    }
  }

  async closeAiSettings(): Promise<void> {
    if ((await this.aiSettingsMenu().count()) > 0) {
      await this.aiSettingsButton().click();
      await expect(this.aiSettingsMenu()).toHaveCount(0);
    }
  }

  async setAlwaysNavigate(enable: boolean): Promise<void> {
    await this.openAiSettings();
    const sw = this.alwaysNavigateSwitch();
    const toggle = this.aiSettingsMenu().locator('label:has([data-test="chatbot-always-navigate"])');
    if (enable) {
      if (!(await sw.isChecked())) {
        await toggle.click();
      }
      await expect(sw).toBeChecked();
    } else {
      if (await sw.isChecked()) {
        await toggle.click();
      }
      await expect(sw).not.toBeChecked();
    }
    await this.closeAiSettings();
  }

  async expectNavigationActionLinks(count: number): Promise<void> {
    const container = this.page.locator('[data-testid="chatbot-navigation-action"]');
    await expect(container).toBeVisible();
    await expect(container.locator('[data-testid^="chatbot-navigation-action-link-"]')).toHaveCount(count);
  }

  async expectNavigationActionsHidden(): Promise<void> {
    await expect(this.page.locator('[data-testid="chatbot-navigation-action"]')).toHaveCount(0);
  }

  async clickNewChat(): Promise<void> {
    await this.chatbotVisible().getByRole('button', { name: 'Clear chat' }).click();
  }

  async expectNewChatModalOpen(): Promise<void> {
    await expect(this.newChatModal()).toBeVisible();
    await expect(this.newChatModal()).toContainText('Confirm chat deletion');
  }

  async expectNewChatModalClosed(): Promise<void> {
    await expect(this.newChatModal()).toHaveCount(0);
  }

  async expectEraseConversationMessage(): Promise<void> {
    await expect(this.newChatModal()).toContainText(
      'Are you sure you want to erase the current chat conversation and start a new chat?'
    );
  }

  async expectProviderChangeMessage(): Promise<void> {
    await expect(this.newChatModal()).toContainText('Changing the AI provider requires starting a new chat.');
  }

  async cancelNewChatModal(): Promise<void> {
    await this.getBySel('new-chat-cancel').click();
  }

  async closeNewChatModalWithX(): Promise<void> {
    await this.newChatModal().getByRole('button', { name: 'Close' }).click();
  }

  async confirmNewChatModal(): Promise<void> {
    await this.getBySel('new-chat-confirm').click();
  }

  async selectSecondProvider(providerName = SECOND_PROVIDER_NAME): Promise<void> {
    await this.openAiSettings();
    await this.aiSettingsMenu().getByTestId('chatbot-model-selector').click();
    await this.page
      .locator('.pf-v6-c-menu__group')
      .filter({ has: this.page.locator('.pf-v6-c-menu__group-title', { hasText: providerName }) })
      .locator('button.pf-v6-c-menu__item')
      .first()
      .click();
  }

  async expectHeaderShowsProvider(providerName: string): Promise<void> {
    await expect(this.chatbotVisible().getByTestId('chatbot-using-model')).toContainText(providerName);
  }

  toolResponseCard(toolName: string): Locator {
    return this.chatbotVisible().getByTestId(`ai-tool-response-${toolName}`);
  }

  async expectRunningToolLabel(toolName: string): Promise<void> {
    const card = this.toolResponseCard(toolName);
    await expect(card).toBeVisible();
    await expect(card).toContainText(toolName);
    await expect(card.locator('.pf-v6-c-spinner')).toBeVisible();
  }

  async expectCompletedToolLabel(toolName: string): Promise<void> {
    const card = this.toolResponseCard(toolName);
    await expect(card).toBeVisible();
    await expect(card).toContainText(toolName);
    await expect(card.locator('.pf-v6-c-spinner')).toHaveCount(0);
  }

  async expectErrorToolLabel(toolName: string): Promise<void> {
    const card = this.toolResponseCard(toolName);
    await expect(card).toBeVisible();
    await expect(card).toContainText('Failed');
  }

  async expandToolResponse(toolName: string): Promise<void> {
    await this.toolResponseCard(toolName).locator('button').first().click();
  }

  async expectToolResponseStatus(toolName: string, expectedStatus: string): Promise<void> {
    const statusText =
      expectedStatus === 'success' || expectedStatus === 'Completed'
        ? 'Completed'
        : expectedStatus === 'error' || expectedStatus === 'Failed'
          ? 'Failed'
          : expectedStatus === 'pending'
            ? toolName
            : expectedStatus;
    await expect(this.toolResponseCard(toolName)).toContainText(statusText);
  }

  async expectToolResponseOutput(toolName: string): Promise<void> {
    await expect(this.toolResponseCard(toolName)).toContainText('Response');
  }

  async expectToolResponseArgsContain(toolName: string, text: string): Promise<void> {
    await expect(this.toolResponseCard(toolName)).toContainText(text);
  }

  async openFullToolResponse(toolName: string): Promise<void> {
    await this.chatbotVisible().getByTestId(`ai-tool-view-full-response-${toolName}`).click();
  }

  async expectToolModalOpen(): Promise<void> {
    await expect(this.toolModal()).toBeVisible();
  }

  async expectToolModalOutput(): Promise<void> {
    await expect(this.toolModal().getByTestId('ai-tool-full-response')).not.toBeEmpty();
  }

  async expectFileAttachmentLabel(label: string): Promise<void> {
    await expect(this.chatbotVisible().locator('.pf-chatbot__file-label-contents', { hasText: label })).toBeVisible();
  }

  async openYamlAttachment(fileName: string): Promise<void> {
    const baseName = fileName.lastIndexOf('.') > 0 ? fileName.slice(0, fileName.lastIndexOf('.')) : fileName;
    await this.chatbotVisible()
      .locator('button.pf-m-clickable')
      .filter({ has: this.page.locator('.pf-chatbot__file-label-contents', { hasText: baseName }) })
      .first()
      .click();
  }

  async expectYamlModalOpen(): Promise<void> {
    await expect(this.yamlModal()).toBeVisible();
  }

  async expectYamlModalClosed(): Promise<void> {
    await expect(this.yamlModal()).toHaveCount(0);
  }

  async expectYamlModalEditorContains(snippet: string): Promise<void> {
    await expect(this.yamlModal().locator('.monaco-editor .view-lines')).toContainText(snippet);
  }

  async closeYamlModal(): Promise<void> {
    // Footer link and header X both expose name "Close"; prefer the footer dismiss control.
    await this.yamlModal().getByRole('contentinfo').getByRole('button', { name: 'Close' }).click();
  }

  async confirmYamlCreate(): Promise<void> {
    await expect(this.yamlModal()).toBeVisible();
    await this.yamlModal().getByRole('button', { name: 'Create' }).click();
  }

  async confirmYamlPatch(): Promise<void> {
    await expect(this.yamlModal()).toBeVisible();
    await this.yamlModal().getByRole('button', { name: 'Patch' }).click();
  }

  async confirmYamlDelete(): Promise<void> {
    await expect(this.yamlModal()).toBeVisible();
    await this.yamlModal().getByRole('button', { name: 'Delete' }).click();
  }

  async expectYamlApplySuccess(operation: 'create' | 'patch' | 'delete', resourceName: string): Promise<void> {
    const labels: Record<string, string> = {
      create: 'Successfully created',
      patch: 'Successfully patched',
      delete: 'Successfully deleted'
    };
    await expect(this.chatbotVisible()).toContainText(labels[operation]);
    await expect(this.chatbotVisible()).toContainText(resourceName);
  }

  async expectDangerErrorAlert(): Promise<void> {
    await expect(this.chatbotVisible().locator('.pf-v6-c-alert.pf-m-danger')).toBeVisible();
  }

  async expectTroubleshootModeSwitchVisible(): Promise<void> {
    await expect(this.chatbotVisible().locator('label[for="chatbot-troubleshoot-mode"]')).toBeVisible();
    await expect(this.chatbotVisible()).toContainText('Troubleshoot mode');
  }

  async selectInteractionMode(mode: 'ask' | 'troubleshoot'): Promise<void> {
    const wantTroubleshoot = mode === 'troubleshoot';
    const sw = this.troubleshootModeSwitch();
    if ((await sw.isChecked()) !== wantTroubleshoot) {
      await this.chatbotVisible().locator('label[for="chatbot-troubleshoot-mode"]').click();
    }
    await this.expectInteractionMode(mode);
  }

  async expectInteractionMode(mode: 'ask' | 'troubleshoot'): Promise<void> {
    if (mode === 'troubleshoot') {
      await expect(this.troubleshootModeSwitch()).toBeChecked();
    } else {
      await expect(this.troubleshootModeSwitch()).not.toBeChecked();
    }
  }

  async expectMessagePlaceholder(placeholder: string): Promise<void> {
    await expect(this.messageInput()).toHaveAttribute('placeholder', placeholder);
  }

  async expectModeDivider(mode: 'ask' | 'troubleshoot'): Promise<void> {
    const modeLabel = mode === 'ask' ? 'Ask' : 'Troubleshoot';
    await expect(this.chatbotVisible().getByTestId('chatbot-mode-divider')).toContainText(
      `New conversation mode: ${modeLabel}`
    );
  }

  async viewIstioConfigList(namespaces: string): Promise<void> {
    await gotoConsolePage(this.page, 'istio', { namespaces });
    await this.getBySel('refresh-button').click();
    await waitForLoadingComplete(this.page);
  }

  async openVirtualServiceDetails(vsName: string, namespace: string): Promise<void> {
    await gotoConsolePage(this.page, `namespaces/${namespace}/istio/networking.istio.io/v1/VirtualService/${vsName}`);
    await waitForLoadingComplete(this.page);
    await expect(this.page.locator('[data-test="istio-config-editor"] .monaco-editor')).toBeVisible({
      timeout: 60_000
    });
  }

  virtualServiceRow(namespace: string, name: string): Locator {
    return this.page.locator(`[data-test*="_Ns${namespace}_VirtualService_${name}"]`);
  }
}
