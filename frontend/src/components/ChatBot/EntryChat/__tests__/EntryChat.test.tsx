import * as React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Provider } from 'react-redux';
import { store } from 'store/ConfigStore';
import { ChatAIActions } from 'actions/ChatAIActions';
import { EntryChat } from '../EntryChat';
import { writeMarkdownRichToClipboard } from 'utils/ClipboardUtils';
import { addWarning } from 'utils/AlertUtils';
import type { Mock } from '@rstest/core';

rstest.mock('utils/ClipboardUtils', () => ({
  writeMarkdownRichToClipboard: rstest.fn()
}));

rstest.mock('utils/AlertUtils', () => ({
  addWarning: rstest.fn()
}));

// Mock @patternfly/chatbot so tests focus on EntryChat logic.
rstest.mock('@patternfly/chatbot', () => ({
  MessageDivider: ({ content }: { content?: string }) => <div data-test="mock-message-divider">{content}</div>,
  Message: ({
    name,
    content,
    isLoading,
    extraContent,
    actions,
    'data-test': dataTest
  }: {
    actions?: { copy?: { onClick: () => void } };
    content?: string;
    'data-test'?: string;
    extraContent?: { afterMainContent?: React.ReactNode; beforeMainContent?: React.ReactNode };
    isLoading?: boolean;
    name?: string;
  }) => (
    <article data-test={dataTest}>
      {name && <span className="message-name">{name}</span>}
      {isLoading ? (
        <>
          <span aria-label="loading" role="progressbar" />
          {/* PF Message renders afterMainContent while loading too. */}
          {extraContent?.afterMainContent}
        </>
      ) : (
        <>
          {content && <span className="message-content">{content}</span>}
          {extraContent?.beforeMainContent}
          {extraContent?.afterMainContent}
          {actions?.copy && (
            <button type="button" data-test="stub-chat-copy" onClick={() => void actions.copy?.onClick()}>
              copy
            </button>
          )}
        </>
      )}
    </article>
  )
}));

const renderEntryChat = (entryIndex: number): ReturnType<typeof render> =>
  render(
    <Provider store={store}>
      <EntryChat entryIndex={entryIndex} />
    </Provider>
  );

describe('EntryChat', () => {
  beforeEach(() => {
    store.dispatch(ChatAIActions.setChatHistoryClear());
    rstest.clearAllMocks();
  });

  // ── User messages ────────────────────────────────────────────────────────────

  describe('user messages', () => {
    it('renders the user text', () => {
      store.dispatch(ChatAIActions.setChatHistoryAdd({ entry: { who: 'user', text: 'What is Kiali?' } }));
      renderEntryChat(0);
      expect(screen.getByText('What is Kiali?')).toBeInTheDocument();
    });

    it('attaches the user data-test attribute to the message root', () => {
      store.dispatch(ChatAIActions.setChatHistoryAdd({ entry: { who: 'user', text: 'Hello' } }));
      renderEntryChat(0);
      expect(screen.getByTestId('kiali__chat-entry-user')).toBeInTheDocument();
    });

    it('renders nothing for a hidden user message', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({ entry: { who: 'user', text: 'context payload', hidden: true } })
      );
      const { container } = renderEntryChat(0);
      expect(container.firstChild).toBeNull();
      expect(screen.queryByText('context payload')).not.toBeInTheDocument();
    });
  });

  describe('mode dividers', () => {
    it('labels the start of a new conversation with the selected mode', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: { id: 'divider-1', mode: 'ask', who: 'divider' }
        })
      );
      renderEntryChat(0);
      expect(screen.getByTestId('chatbot-mode-divider')).toHaveTextContent('New conversation mode:');
      expect(screen.getByTestId('chatbot-mode-divider')).toHaveTextContent('Ask');
    });
  });

  // ── AI messages ──────────────────────────────────────────────────────────────

  describe('AI messages', () => {
    it('renders the AI message text', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-1',
            who: 'ai',
            text: 'Kiali is a service mesh UI.',
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.getByText('Kiali is a service mesh UI.')).toBeInTheDocument();
    });

    it('attaches the AI data-test attribute to the message root', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: { id: 'ai-dt', who: 'ai', text: 'Hi', isStreaming: false, isCancelled: false, isTruncated: false }
        })
      );
      renderEntryChat(0);
      expect(screen.getByTestId('kiali__chat-entry-ai')).toBeInTheDocument();
    });

    it('shows a warning when embedded copy fails', async () => {
      (writeMarkdownRichToClipboard as Mock).mockResolvedValue(false);

      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-copy-fail',
            who: 'ai',
            text: 'Body',
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      fireEvent.click(screen.getByTestId('stub-chat-copy'));

      await waitFor(() => {
        expect(addWarning).toHaveBeenCalledWith('Unable to copy to clipboard.');
      });
    });

    it('renders a loading spinner while the message is streaming and no text has arrived yet', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-stream',
            who: 'ai',
            text: '',
            isStreaming: true,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.getByRole('progressbar', { name: /loading/i })).toBeInTheDocument();
    });

    it('does not show a loading spinner once streaming has finished', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: { id: 'ai-done', who: 'ai', text: 'Done.', isStreaming: false, isCancelled: false, isTruncated: false }
        })
      );
      renderEntryChat(0);
      expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    });

    it('does not show a loading spinner when cancelled even if isStreaming is true', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-cancel-stream',
            who: 'ai',
            text: '',
            isStreaming: true,
            isCancelled: true,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    });
  });

  // ── Error states ─────────────────────────────────────────────────────────────

  describe('error state', () => {
    it('renders a danger alert when the AI message has an error', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-err',
            who: 'ai',
            text: '',
            // When moreInfo is absent/empty, the title becomes the generic fallback
            // and the message is rendered as the alert body.
            error: { message: 'Service unavailable', moreInfo: '' },
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      // PF v6 Alert renders its title in an h4 (not via role="alert").
      // The fallback title text is used because moreInfo is empty.
      expect(screen.getByRole('heading', { name: /Error querying Kiali AI/i })).toBeInTheDocument();
      // The error message text is shown as the alert body (not expandable).
      expect(screen.getByText('Service unavailable')).toBeInTheDocument();
    });

    it('shows the error message in the expandable alert title when moreInfo is present', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-err-info',
            who: 'ai',
            text: '',
            // When moreInfo is present, entry.error.message becomes the title and
            // moreInfo becomes the collapsible body (collapsed by default).
            error: { message: 'Connection error', moreInfo: 'Timeout after 30 s' },
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      // The error message is the alert title (always visible).
      expect(screen.getByRole('heading', { name: /Connection error/i })).toBeInTheDocument();
      // PF v6 expandable Alert toggle button has aria-label like "Danger alert details".
      // Click it to reveal the moreInfo body.
      fireEvent.click(screen.getByRole('button', { name: /alert details/i }));
      expect(screen.getByText('Timeout after 30 s')).toBeInTheDocument();
    });
  });

  // ── Cancelled state ───────────────────────────────────────────────────────────

  describe('cancelled state', () => {
    it('renders an info alert when the message is cancelled', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-cancelled',
            who: 'ai',
            text: '',
            isCancelled: true,
            isStreaming: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.getByText('Cancelled')).toBeInTheDocument();
    });
  });

  describe('truncated state', () => {
    it('renders partial response text before the truncation warning', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-truncated',
            who: 'ai',
            text: 'Partial answer',
            isCancelled: false,
            isStreaming: false,
            isTruncated: true
          }
        })
      );
      renderEntryChat(0);
      const partialAnswer = screen.getByText('Partial answer');
      const warnings = screen.getAllByText('Response truncated due to output length limit.');
      expect(warnings).toHaveLength(1);
      expect(partialAnswer.compareDocumentPosition(warnings[0]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('does not render a truncation warning when there is no response text', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-truncated-empty',
            who: 'ai',
            text: '',
            isCancelled: false,
            isStreaming: false,
            isTruncated: true
          }
        })
      );
      renderEntryChat(0);
      expect(screen.queryByText('Response truncated due to output length limit.')).not.toBeInTheDocument();
    });

    it('shows streamed text while the response is still loading once tokens arrive', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-stream-truncated',
            who: 'ai',
            text: 'Partial answer so far',
            isCancelled: false,
            isStreaming: true,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.getByText('Partial answer so far')).toBeInTheDocument();
      expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    });
  });

  // ── Copy action and answers without text ─────────────────────────────────────

  describe('answers without text', () => {
    beforeEach(() => {
      // Default preference is now true; these cases assert the manual-link path.
      store.dispatch(ChatAIActions.setAlwaysNavigate({ alwaysNavigate: false }));
    });

    const aiEntry = (overrides: Record<string, unknown>): void => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-entry',
            who: 'ai',
            text: '',
            isCancelled: false,
            isStreaming: false,
            isTruncated: false,
            ...overrides
          }
        })
      );
    };
    const workloadLink = {
      title: 'View workload Details',
      kind: 'navigation',
      payload: '/namespaces/bookinfo/workloads/echo-service'
    };

    it('offers copy for an answer with text and copies that text', () => {
      (writeMarkdownRichToClipboard as Mock).mockResolvedValue(true);
      aiEntry({ text: 'The workload is healthy.' });
      renderEntryChat(0);
      fireEvent.click(screen.getByTestId('stub-chat-copy'));
      expect(writeMarkdownRichToClipboard).toHaveBeenCalledWith('The workload is healthy.');
    });

    it('shows a link-only answer with a line saying where the link goes and no copy', () => {
      aiEntry({ actions: [workloadLink] });
      renderEntryChat(0);
      expect(screen.getByTestId('chatbot-navigation-action-intro')).toBeInTheDocument();
      expect(screen.getByText('View workload Details')).toBeInTheDocument();
      expect(screen.queryByTestId('stub-chat-copy')).not.toBeInTheDocument();
      expect(screen.queryByText('No answer was returned.')).not.toBeInTheDocument();
      expect(screen.queryByTestId('chatbot-navigation-action-status')).not.toBeInTheDocument();
    });

    describe('when the chatbot navigates by itself', () => {
      beforeEach(() => {
        store.dispatch(ChatAIActions.setAlwaysNavigate({ alwaysNavigate: true }));
      });

      afterEach(() => {
        store.dispatch(ChatAIActions.setAlwaysNavigate({ alwaysNavigate: false }));
      });

      it('says where a link-only answer went instead of showing an empty message', () => {
        aiEntry({ actions: [workloadLink] });
        renderEntryChat(0);
        const status = screen.getByTestId('chatbot-navigation-action-status');
        expect(status).toHaveTextContent('Navigating to');
        expect(status).toHaveTextContent('workload Details');
        expect(status).not.toHaveTextContent('View');
        expect(screen.queryByTestId('chatbot-navigation-action')).not.toBeInTheDocument();
        expect(screen.queryByText('No answer was returned.')).not.toBeInTheDocument();
      });

      it('names the first link, the one it opens', () => {
        aiEntry({
          text: 'Here it is.',
          actions: [workloadLink, { title: 'View Mesh Graph', kind: 'navigation', payload: '/mesh' }]
        });
        renderEntryChat(0);
        const status = screen.getByTestId('chatbot-navigation-action-status');
        expect(status).toHaveTextContent('Navigating to');
        expect(status).toHaveTextContent('workload Details');
        expect(status).not.toHaveTextContent('View');
        expect(status).not.toHaveTextContent('Mesh Graph');
      });
    });

    it('does not add the line when the answer has text above the link', () => {
      aiEntry({ text: 'Here it is.', actions: [workloadLink] });
      renderEntryChat(0);
      expect(screen.getByText('View workload Details')).toBeInTheDocument();
      expect(screen.queryByTestId('chatbot-navigation-action-intro')).not.toBeInTheDocument();
    });

    it('says no answer was returned instead of showing only a copy button', () => {
      aiEntry({});
      renderEntryChat(0);
      expect(screen.getByText('No answer was returned.')).toBeInTheDocument();
      expect(screen.queryByTestId('stub-chat-copy')).not.toBeInTheDocument();
    });

    it('does not say no answer was returned while the answer is still streaming', () => {
      aiEntry({ isStreaming: true });
      renderEntryChat(0);
      expect(screen.queryByText('No answer was returned.')).not.toBeInTheDocument();
    });
  });

  // ── Sources / references ─────────────────────────────────────────────────────

  describe('referenced documentation sources', () => {
    it('renders without errors when the AI message has valid referenced docs', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-refs',
            who: 'ai',
            text: 'See the docs.',
            references: [{ doc_title: 'Kiali Guide', doc_url: 'https://kiali.io/docs/guide' }],
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.getByText('See the docs.')).toBeInTheDocument();
    });

    it('ignores references that lack a valid http URL', () => {
      store.dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'ai-bad-ref',
            who: 'ai',
            text: 'No valid refs.',
            references: [{ doc_title: 'Bad ref', doc_url: 'not-a-url' }],
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );
      renderEntryChat(0);
      expect(screen.getByText('No valid refs.')).toBeInTheDocument();
    });
  });
});
