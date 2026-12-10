import { act, fireEvent, render, waitFor } from '@testing-library/react';
import type { Mock } from '@rstest/core';
import type { Map as ImmutableMap } from 'immutable';
import { Provider } from 'react-redux';
import { store } from 'store/ConfigStore';
import { ChatAIActions } from 'actions/ChatAIActions';
import { LoginActions } from 'actions/LoginActions';
import { Prompt } from '../Prompt';
import * as API from 'services/Api';

// lodash-es stubs: replace with equivalent inline implementations so the module loads correctly.
rstest.mock('lodash-es', () => ({
  throttle: (fn: (...args: unknown[]) => unknown) => {
    const throttled = ((...args: unknown[]) => fn(...args)) as ((...args: unknown[]) => unknown) & {
      cancel: () => void;
    };
    throttled.cancel = () => undefined;
    return throttled;
  },
  uniqueId: (() => {
    let counter = 0;
    return (prefix = '') => `${prefix}${++counter}`;
  })()
}));

rstest.mock('services/Api', () => ({
  deleteChatConversations: rstest.fn(),
  postChatAI: rstest.fn(),
  getChatPrompts: rstest.fn()
}));

rstest.mock('react-router', () => ({
  useLocation: () => ({ pathname: '/overview' })
}));

rstest.mock('app/History', () => ({
  navigateApp: rstest.fn(),
  router: { navigate: rstest.fn() }
}));

rstest.mock('../hooks/useLocationContext', () => ({
  useLocationContext: () => [undefined, undefined, undefined, undefined]
}));

rstest.mock('../hooks/useChatResourceHealth', () => ({
  useChatResourceHealth: () => undefined
}));

rstest.mock('../EntryChat/ToolModal', () => ({
  ToolModal: () => null
}));

// Lightweight MessageBar stub: textarea + send/stop buttons for prompt/context tests.
rstest.mock('@patternfly/chatbot', () => {
  const ReactModule = require('react');
  return {
    ChatbotDisplayMode: { default: 'default', docked: 'docked', embedded: 'embedded', fullscreen: 'fullscreen' },
    MessageBar: ({
      handleStopButton,
      hasStopButton,
      innerRef,
      isSendButtonDisabled,
      onChange,
      onSendMessage,
      value
    }: {
      handleStopButton?: () => void;
      hasStopButton?: boolean;
      innerRef?: React.RefObject<HTMLTextAreaElement>;
      isSendButtonDisabled?: boolean;
      onChange?: (e: { target: { value: string } }) => void;
      onSendMessage?: () => void;
      value?: string;
    }) =>
      ReactModule.createElement(
        ReactModule.Fragment,
        null,
        ReactModule.createElement('textarea', {
          'data-test': 'mock-prompt-input',
          onChange: (e: { target: { value: string } }) => onChange?.(e),
          ref: innerRef,
          value: value ?? ''
        }),
        ReactModule.createElement(
          'button',
          {
            'data-test': 'mock-send-button',
            disabled: isSendButtonDisabled,
            onClick: onSendMessage
          },
          'Send'
        ),
        hasStopButton
          ? ReactModule.createElement(
              'button',
              {
                'data-test': 'mock-stop-button',
                onClick: handleStopButton
              },
              'Stop'
            )
          : null
      )
  };
});

const renderPrompt = (): ReturnType<typeof render> =>
  render(
    <Provider store={store}>
      <Prompt scrollIntoView={rstest.fn()} />
    </Provider>
  );

describe('Prompt error handling', () => {
  beforeEach(() => {
    rstest.clearAllMocks();
    store.dispatch(ChatAIActions.setChatHistoryClear());
    store.dispatch(ChatAIActions.clearPendingPrompt());
    store.dispatch(ChatAIActions.setConversationID({ id: undefined }));
    store.dispatch(ChatAIActions.setInteractionMode({ interactionMode: 'ask' }));
    store.dispatch(ChatAIActions.setQuery(''));
    store.dispatch(ChatAIActions.setReviewPromptBeforeSend({ reviewPromptBeforeSend: false }));
    (API.getChatPrompts as Mock).mockResolvedValue({ data: [] });
  });

  it('dispatches an error entry when the API returns a non-200 status', async () => {
    (API.postChatAI as Mock).mockResolvedValue({
      status: 500,
      statusText: 'Internal Server Error',
      body: null
    });

    store.dispatch(ChatAIActions.setQuery('What is the mesh status?'));

    const { getByTestId } = renderPrompt();

    await act(async () => {
      fireEvent.click(getByTestId('mock-send-button'));
    });

    await waitFor(() => {
      const lastEntry = store.getState().ai.chat.chatHistory.last() as ImmutableMap<string, unknown> | undefined;
      expect(lastEntry?.get('isStreaming')).toBe(false);
      const error = lastEntry?.get('error') as { message: string } | undefined;
      expect(error).toBeDefined();
      expect(error?.message).toContain('Internal Server Error');
      expect(lastEntry?.get('who')).toBe('ai');
    });
  });

  it('dispatches an error entry when the stream throws a non-AbortError', async () => {
    const networkError = new Error('Network connection lost');
    networkError.name = 'TypeError';
    (API.postChatAI as Mock).mockRejectedValue(networkError);

    store.dispatch(ChatAIActions.setQuery('What is the mesh status?'));

    const { getByTestId } = renderPrompt();

    await act(async () => {
      fireEvent.click(getByTestId('mock-send-button'));
    });

    await waitFor(() => {
      const lastEntry = store.getState().ai.chat.chatHistory.last() as ImmutableMap<string, unknown> | undefined;
      expect(lastEntry?.get('isStreaming')).toBe(false);
      expect(lastEntry?.get('error')).toBeDefined();
      expect(lastEntry?.get('who')).toBe('ai');
    });
  });

  it('keeps troubleshoot thinking output when a network error happens after tokens', async () => {
    const encoder = new TextEncoder();
    const tokenChunk = `data: ${JSON.stringify({ event: 'token', data: { token: 'Partial investigation notes' } })}\n`;
    let reads = 0;
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: {
        getReader: () => ({
          read: async () => {
            reads += 1;
            if (reads === 1) {
              return { done: false, value: encoder.encode(tokenChunk) };
            }
            const networkError = new Error('Network connection lost');
            networkError.name = 'TypeError';
            throw networkError;
          }
        })
      }
    });

    store.dispatch(ChatAIActions.setInteractionMode({ interactionMode: 'troubleshoot' }));
    store.dispatch(ChatAIActions.setQuery('Why is productpage failing?'));

    const { getByTestId } = renderPrompt();

    await act(async () => {
      fireEvent.click(getByTestId('mock-send-button'));
    });

    await waitFor(() => {
      const lastEntry = store.getState().ai.chat.chatHistory.last() as ImmutableMap<string, unknown> | undefined;
      expect(lastEntry?.get('isStreaming')).toBe(false);
      expect(lastEntry?.get('error')).toBeDefined();
      expect(lastEntry?.getIn(['deepThinking', 'body'])).toBe('Partial investigation notes');
      expect(lastEntry?.getIn(['deepThinking', 'isLoading'])).toBe(false);
      expect(lastEntry?.getIn(['deepThinking', 'toggleContent'])).toBe('Show thinking');
    });
  });

  it('does not dispatch an error entry when the stream is aborted by the user', async () => {
    const abortError = new Error('The user aborted a request');
    abortError.name = 'AbortError';
    (API.postChatAI as Mock).mockRejectedValue(abortError);

    const usageRefresh = rstest.fn();
    window.addEventListener('kiali:ai-response-received', usageRefresh);

    store.dispatch(ChatAIActions.setQuery('Cancel me'));

    const { getByTestId } = renderPrompt();

    await act(async () => {
      fireEvent.click(getByTestId('mock-send-button'));
    });

    // AbortError must not set an error field; cancel/finalize marks the entry stopped.
    await waitFor(() => {
      const lastEntry = store.getState().ai.chat.chatHistory.last() as ImmutableMap<string, unknown> | undefined;
      expect(lastEntry?.get('error')).toBeUndefined();
      expect(lastEntry?.get('isCancelled')).toBe(true);
      expect(lastEntry?.get('isStreaming')).toBe(false);
    });

    // Aborted streams still bill partial tokens; refresh usage so request_count includes them.
    await waitFor(() => {
      expect(usageRefresh).toHaveBeenCalled();
    });
    window.removeEventListener('kiali:ai-response-received', usageRefresh);
  });

  it('stops troubleshoot Thinking loading when the stop button cancels the stream', async () => {
    const encoder = new TextEncoder();
    const tokenChunk = `data: ${JSON.stringify({ event: 'token', data: { token: 'Still investigating' } })}\n`;
    let finishRead!: (chunk: { done: boolean; value: Uint8Array }) => void;
    const read = rstest
      .fn()
      .mockImplementationOnce(async () => ({ done: false, value: encoder.encode(tokenChunk) }))
      .mockImplementationOnce(
        () =>
          new Promise(resolve => {
            finishRead = resolve;
          })
      );
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: { getReader: () => ({ read }) }
    });

    store.dispatch(ChatAIActions.setInteractionMode({ interactionMode: 'troubleshoot' }));
    store.dispatch(ChatAIActions.setQuery('Why is productpage failing?'));

    const { getByTestId } = renderPrompt();

    await act(async () => {
      fireEvent.click(getByTestId('mock-send-button'));
    });

    await waitFor(() => {
      const lastEntry = store.getState().ai.chat.chatHistory.last() as ImmutableMap<string, unknown> | undefined;
      expect(lastEntry?.getIn(['deepThinking', 'isLoading'])).toBe(true);
      expect(lastEntry?.getIn(['deepThinking', 'body'])).toBe('Still investigating');
    });

    await act(async () => {
      fireEvent.click(getByTestId('mock-stop-button'));
    });

    await waitFor(() => {
      const lastEntry = store.getState().ai.chat.chatHistory.last() as ImmutableMap<string, unknown> | undefined;
      expect(lastEntry?.get('isCancelled')).toBe(true);
      expect(lastEntry?.get('isStreaming')).toBe(false);
      expect(lastEntry?.getIn(['deepThinking', 'isLoading'])).toBe(false);
      expect(lastEntry?.getIn(['deepThinking', 'body'])).toBe('Still investigating');
      expect(lastEntry?.getIn(['deepThinking', 'toggleContent'])).toBe('Show thinking');
      // i18n test stub leaves the key; production interpolates "Thought for N seconds".
      expect(String(lastEntry?.getIn(['deepThinking', 'subheading']) ?? '')).toContain('Thought for');
    });

    // Unblock the hanging reader so the AbortError path can settle cleanly.
    await act(async () => {
      finishRead({ done: true, value: new Uint8Array() });
    });
  });

  it('discards a late stream event after logout even when the drawer was already closed', async () => {
    let finishRead!: (chunk: { done: boolean; value: Uint8Array }) => void;
    const read = rstest
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise(resolve => {
            finishRead = resolve;
          })
      )
      .mockResolvedValue({ done: true });
    const postChat = API.postChatAI as Mock;
    postChat.mockResolvedValue({ status: 200, body: { getReader: () => ({ read }) } });
    store.dispatch(ChatAIActions.setQuery('Investigate reviews'));
    const { getByTestId, unmount } = renderPrompt();
    fireEvent.click(getByTestId('mock-send-button'));
    await waitFor(() => expect(read).toHaveBeenCalled());

    const signal = postChat.mock.calls[0][3] as AbortSignal;
    unmount();
    expect(signal.aborted).toBe(false);
    store.dispatch(LoginActions.logoutSuccess());
    expect(signal.aborted).toBe(true);
    store.dispatch(LoginActions.loginSuccess({ username: 'next-user', expiresOn: '2099-01-01' }));
    store.dispatch(ChatAIActions.setConversationID({ id: 'new-conversation' }));
    await act(async () => {
      finishRead({
        done: false,
        value: new TextEncoder().encode('data: {"event":"start","data":{"conversation_id":"old-conversation"}}\n')
      });
    });
    expect(store.getState().ai.chat.conversationID).toBe('new-conversation');
    expect(store.getState().ai.chat.chatHistory.size).toBe(0);
  });

  it('sends a prompt requested from outside the chatbot', async () => {
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: null
    });

    renderPrompt();

    await act(async () => {
      store.dispatch(ChatAIActions.setPendingPrompt('Why is productpage failing?'));
    });

    await waitFor(() => {
      const userEntry = store.getState().ai.chat.chatHistory.first() as ImmutableMap<string, unknown> | undefined;
      expect(userEntry?.get('who')).toBe('user');
      expect(userEntry?.get('text')).toBe('Why is productpage failing?');
      expect(store.getState().ai.chat.pendingPrompt).toBeUndefined();
      expect(API.postChatAI).toHaveBeenCalled();
    });
  });

  it('drafts a prompt into the input when review before send is enabled', async () => {
    store.dispatch(ChatAIActions.setReviewPromptBeforeSend({ reviewPromptBeforeSend: true }));
    renderPrompt();

    await act(async () => {
      store.dispatch(ChatAIActions.setPendingPrompt('Why is productpage failing?'));
    });

    await waitFor(() => {
      expect(store.getState().ai.chat.query).toBe('Why is productpage failing?');
      expect(store.getState().ai.chat.pendingPrompt).toBeUndefined();
      expect(store.getState().ai.chat.chatHistory.size).toBe(0);
      expect(API.postChatAI).not.toHaveBeenCalled();
    });
  });

  it('switches the chatbot selector to ask when an ask prompt is requested', async () => {
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: null
    });

    store.dispatch(ChatAIActions.setInteractionMode({ interactionMode: 'troubleshoot' }));
    renderPrompt();

    await act(async () => {
      store.dispatch(
        ChatAIActions.setPendingPrompt({
          interactionMode: 'ask',
          text: 'Why is productpage failing?'
        })
      );
    });

    await waitFor(() => {
      const history = store.getState().ai.chat.chatHistory;
      const userEntry = history.get(0) as ImmutableMap<string, unknown> | undefined;
      expect(userEntry?.get('who')).toBe('user');
      expect(store.getState().ai.chat.interactionMode).toBe('ask');
      expect(API.deleteChatConversations).not.toHaveBeenCalled();
      expect(API.postChatAI).toHaveBeenCalledWith(
        expect.anything(),
        expect.anything(),
        expect.objectContaining({
          interaction_mode: 'ask',
          query: expect.stringContaining('Why is productpage failing?')
        }),
        expect.anything()
      );
    });
  });

  it('starts a new conversation when the mode changes and a conversation already exists', async () => {
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: null
    });
    (API.deleteChatConversations as Mock).mockResolvedValue({});

    store.dispatch(ChatAIActions.setChatHistoryAdd({ entry: { who: 'user', text: 'earlier question' } }));
    store.dispatch(ChatAIActions.setConversationID({ id: 'old-conversation' }));
    store.dispatch(ChatAIActions.setInteractionMode({ interactionMode: 'troubleshoot' }));
    renderPrompt();

    await act(async () => {
      store.dispatch(
        ChatAIActions.setPendingPrompt({
          interactionMode: 'ask',
          text: 'Why is productpage failing?'
        })
      );
    });

    await waitFor(() => {
      const history = store.getState().ai.chat.chatHistory;
      const divider = history.get(0) as ImmutableMap<string, unknown> | undefined;
      expect(divider?.get('who')).toBe('divider');
      expect(divider?.get('mode')).toBe('ask');
      expect(history.some(entry => entry?.get('text') === 'earlier question')).toBe(false);
      expect(store.getState().ai.chat.interactionMode).toBe('ask');
      expect(store.getState().ai.chat.conversationID).toBe('');
      expect(API.deleteChatConversations).toHaveBeenCalledWith('old-conversation');
      expect(API.postChatAI).toHaveBeenCalledWith(
        expect.anything(),
        expect.anything(),
        expect.objectContaining({
          conversation_id: '',
          interaction_mode: 'ask',
          query: expect.stringContaining('Why is productpage failing?')
        }),
        expect.anything()
      );
    });
  });

  it('does not delete the conversation when a mode-crossing prompt is only drafted for review', async () => {
    (API.deleteChatConversations as Mock).mockResolvedValue({});
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: null
    });

    store.dispatch(ChatAIActions.setReviewPromptBeforeSend({ reviewPromptBeforeSend: true }));
    store.dispatch(ChatAIActions.setChatHistoryAdd({ entry: { who: 'user', text: 'earlier question' } }));
    store.dispatch(ChatAIActions.setConversationID({ id: 'old-conversation' }));
    store.dispatch(ChatAIActions.setInteractionMode({ interactionMode: 'troubleshoot' }));
    const { getByTestId } = renderPrompt();

    await act(async () => {
      store.dispatch(
        ChatAIActions.setPendingPrompt({
          interactionMode: 'ask',
          text: 'Why is productpage failing?'
        })
      );
    });

    await waitFor(() => {
      expect(store.getState().ai.chat.query).toBe('Why is productpage failing?');
      expect(store.getState().ai.chat.interactionMode).toBe('ask');
      expect(store.getState().ai.chat.conversationID).toBe('old-conversation');
      expect(store.getState().ai.chat.chatHistory.some(entry => entry?.get('text') === 'earlier question')).toBe(true);
      expect(API.deleteChatConversations).not.toHaveBeenCalled();
      expect(API.postChatAI).not.toHaveBeenCalled();
    });

    await act(async () => {
      fireEvent.click(getByTestId('mock-send-button'));
    });

    await waitFor(() => {
      expect(API.deleteChatConversations).toHaveBeenCalledWith('old-conversation');
      expect(store.getState().ai.chat.conversationID).toBe('');
      expect(API.postChatAI).toHaveBeenCalledWith(
        expect.anything(),
        expect.anything(),
        expect.objectContaining({
          conversation_id: '',
          interaction_mode: 'ask',
          query: expect.stringContaining('Why is productpage failing?')
        }),
        expect.anything()
      );
    });
  });

  it('explains a troubleshooting prompt with a bot confirm message and waits for Yes before sending', async () => {
    (API.postChatAI as Mock).mockResolvedValue({
      status: 200,
      body: null
    });

    renderPrompt();

    await act(async () => {
      store.dispatch(
        ChatAIActions.setPendingPrompt({
          interactionMode: 'troubleshoot',
          intro:
            'We are going to analyze the issue and make a proposal to fix productpage errors. Nothing will be changed without your approval.',
          text: 'Why is productpage failing?'
        })
      );
    });

    await waitFor(() => {
      const history = store.getState().ai.chat.chatHistory;
      const intro = history.get(0) as ImmutableMap<string, unknown> | undefined;
      expect(intro?.get('who')).toBe('ai');
      expect(intro?.get('text')).toBe(
        'We are going to analyze the issue and make a proposal to fix productpage errors. Nothing will be changed without your approval.'
      );
      expect(intro?.get('awaitingConfirm')).toBe(true);
      expect(intro?.get('confirmPrompt')).toBe('Why is productpage failing?');
      expect(history.size).toBe(1);
      expect(store.getState().ai.chat.interactionMode).toBe('troubleshoot');
      expect(API.postChatAI).not.toHaveBeenCalled();
    });

    const confirmId = store.getState().ai.chat.chatHistory.getIn([0, 'id']) as string;

    await act(async () => {
      store.dispatch(
        ChatAIActions.setPendingPrompt({
          forceSend: true,
          hideUser: true,
          interactionMode: 'troubleshoot',
          reuseEntryId: confirmId,
          text: 'Why is productpage failing?'
        })
      );
    });

    await waitFor(() => {
      const history = store.getState().ai.chat.chatHistory;
      expect(history.size).toBe(1);
      const starting = history.get(0) as ImmutableMap<string, unknown> | undefined;
      expect(starting?.get('id')).toBe(confirmId);
      expect(starting?.get('awaitingConfirm')).toBe(false);
      expect(starting?.getIn(['deepThinking', 'isLoading'])).toBe(true);
      expect(starting?.get('isStreaming')).toBe(true);
      expect(String(starting?.get('text') ?? '')).toMatch(/Starting the investigation/i);
      // The investigation prompt must not appear as a visible user message.
      expect(
        history.some(
          (entry: ImmutableMap<string, unknown>) =>
            entry.get('who') === 'user' && String(entry.get('text') ?? '').includes('Why is productpage failing?')
        )
      ).toBe(false);
      expect(API.postChatAI).toHaveBeenCalledWith(
        expect.anything(),
        expect.anything(),
        expect.objectContaining({
          interaction_mode: 'troubleshoot',
          query: expect.stringContaining('Why is productpage failing?')
        }),
        expect.anything()
      );
    });
  });
});

describe('Prompt health-history chat context', () => {
  beforeEach(() => {
    rstest.clearAllMocks();
    store.dispatch(ChatAIActions.setChatHistoryClear());
    store.dispatch(ChatAIActions.setChatContext(''));
    store.dispatch(ChatAIActions.setQuery(''));
    (API.getChatPrompts as Mock).mockResolvedValue({ data: [] });
  });

  it('clears supplemental chat context when the user edits the pre-filled prompt', async () => {
    store.dispatch(ChatAIActions.setChatContext('Health history investigation: MCP tools'));
    store.dispatch(ChatAIActions.setQuery('Pre-filled health history prompt'));

    const { getByTestId } = renderPrompt();

    expect(store.getState().ai.chat.chatContext).toContain('Health history investigation');

    await act(async () => {
      fireEvent.change(getByTestId('mock-prompt-input'), {
        target: { value: 'Pre-filled health history prompt edited' }
      });
    });

    expect(store.getState().ai.chat.chatContext).toBe('');
    expect(store.getState().ai.chat.query).toBe('Pre-filled health history prompt edited');
  });

  it('clears supplemental chat context when the user clears the pre-filled prompt', async () => {
    store.dispatch(ChatAIActions.setChatContext('Health history investigation: MCP tools'));
    store.dispatch(ChatAIActions.setQuery('Pre-filled health history prompt'));

    const { getByTestId } = renderPrompt();

    await act(async () => {
      fireEvent.change(getByTestId('mock-prompt-input'), { target: { value: '' } });
    });

    expect(store.getState().ai.chat.chatContext).toBe('');
    expect(store.getState().ai.chat.query).toBe('');
  });
});
