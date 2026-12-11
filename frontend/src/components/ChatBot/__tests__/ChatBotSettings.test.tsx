import * as React from 'react';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Provider } from 'react-redux';
import { ChatAIActions } from 'actions/ChatAIActions';
import { store } from 'store/ConfigStore';
import { KIALI_CHAT_ALWAYS_NAVIGATE, KIALI_CHAT_REVIEW_PROMPT_BEFORE_SEND } from 'types/Common';
import { ChatBotSettings } from '../ChatBotSettings';

rstest.mock('@patternfly/chatbot', () => {
  const ReactModule = require('react');
  return {
    SettingsForm: ({
      fields,
      isCompact
    }: {
      fields?: { field: React.ReactElement; id: string; label: string }[];
      isCompact?: boolean;
    }) =>
      ReactModule.createElement(
        'div',
        { 'data-compact': isCompact ? 'true' : undefined, 'data-test': 'mock-settings-form' },
        (fields ?? []).map(field =>
          ReactModule.createElement(
            'div',
            { key: field.id },
            ReactModule.createElement('label', { htmlFor: field.id }, field.label),
            field.field
          )
        )
      )
  };
});

const renderSettings = (
  onSelectProviderModel: (
    _event: React.MouseEvent<Element, MouseEvent> | undefined,
    value: string | number | undefined
  ) => void = rstest.fn()
): ReturnType<typeof render> =>
  render(
    <Provider store={store}>
      <ChatBotSettings onSelectProviderModel={onSelectProviderModel} />
    </Provider>
  );

describe('ChatBotSettings', () => {
  beforeEach(() => {
    localStorage.clear();
    store.dispatch(ChatAIActions.setAlwaysNavigate({ alwaysNavigate: false }));
    store.dispatch(ChatAIActions.setReviewPromptBeforeSend({ reviewPromptBeforeSend: false }));
    store.dispatch(
      ChatAIActions.setAIChat({
        allowed: true,
        defaultProvider: 'openai',
        enabled: true,
        providers: [
          {
            defaultModel: 'gpt-4o',
            description: 'OpenAI',
            models: [
              { description: 'GPT-4o', model: 'gpt-4o', name: 'gpt-4o' },
              { description: 'GPT-4o mini', model: 'gpt-4o-mini', name: 'gpt-4o-mini' }
            ],
            name: 'openai'
          }
        ],
        store: { enabled: false }
      })
    );
    store.dispatch(ChatAIActions.setSelectedProvider({ provider: 'openai' }));
    store.dispatch(ChatAIActions.setSelectedModel({ model: 'gpt-4o' }));
  });

  it('opens compact settings with model selector and toggles preferences', async () => {
    renderSettings();

    await userEvent.click(screen.getByTestId('chatbot-ai-settings'));

    expect(screen.getByTestId('chatbot-ai-settings-menu')).toBeInTheDocument();
    expect(screen.getByTestId('mock-settings-form')).toHaveAttribute('data-compact', 'true');
    expect(screen.getByTestId('chatbot-model-selector')).toBeInTheDocument();
    expect(screen.getByText('Provider / model')).toBeInTheDocument();

    await userEvent.click(screen.getByTestId('chatbot-always-navigate'));
    await waitFor(() => {
      expect(store.getState().ai.chat.alwaysNavigate).toBe(true);
      expect(localStorage.getItem(KIALI_CHAT_ALWAYS_NAVIGATE)).toBe('true');
    });

    await userEvent.click(screen.getByTestId('chatbot-review-prompt-before-send'));
    await waitFor(() => {
      expect(store.getState().ai.chat.reviewPromptBeforeSend).toBe(true);
      expect(localStorage.getItem(KIALI_CHAT_REVIEW_PROMPT_BEFORE_SEND)).toBe('true');
    });
  });

  it('notifies when a different model is selected', async () => {
    const onSelectProviderModel = rstest.fn();
    renderSettings(onSelectProviderModel);

    await userEvent.click(screen.getByTestId('chatbot-ai-settings'));
    await userEvent.click(screen.getByTestId('chatbot-model-selector'));
    await userEvent.click(screen.getByRole('option', { name: 'gpt-4o-mini' }));

    expect(onSelectProviderModel).toHaveBeenCalled();
    expect(onSelectProviderModel.mock.calls[0][1]).toBe('openai:gpt-4o-mini');
  });
});
