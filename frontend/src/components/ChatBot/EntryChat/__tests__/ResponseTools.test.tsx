import { fireEvent, render, screen } from '@testing-library/react';
import { Provider } from 'react-redux';
import { store } from 'store/ConfigStore';
import { ChatAIActions } from 'actions/ChatAIActions';
import { ResponseTools } from '../ResponseTools';
import { CONTENT_PREVIEW_CHARS } from '../toolResponseMarkdown';

rstest.mock('@patternfly/chatbot', () => {
  const ReactModule = require('react');
  return {
    MarkdownContent: ({ content, shouldRetainStyles }: { content?: string; shouldRetainStyles?: boolean }) =>
      ReactModule.createElement(
        'pre',
        {
          'data-retain-styles': shouldRetainStyles ? 'true' : undefined,
          'data-test': 'tool-body'
        },
        content
      ),
    ToolCall: ({
      isLoading,
      loadingText,
      titleText
    }: {
      isLoading?: boolean;
      loadingText?: string;
      titleText?: string;
    }) =>
      ReactModule.createElement(
        'div',
        { 'data-loading': isLoading ? 'true' : undefined, 'data-test': 'mock-tool-call' },
        isLoading ? loadingText : titleText
      ),
    ToolResponse: ({
      body,
      shouldRetainStyles,
      subheading,
      toggleContent
    }: {
      body?: React.ReactNode;
      shouldRetainStyles?: boolean;
      subheading?: string;
      toggleContent?: React.ReactNode;
    }) =>
      ReactModule.createElement(
        'div',
        {
          'data-retain-styles': shouldRetainStyles ? 'true' : undefined,
          'data-test': 'mock-tool-response'
        },
        ReactModule.createElement('button', { type: 'button' }, toggleContent),
        subheading && ReactModule.createElement('div', { 'data-test': 'tool-subheading' }, subheading),
        body && ReactModule.createElement('div', { 'data-test': 'tool-response-body' }, body)
      )
  };
});

const ENTRY_ID = 'rt-test-entry';

const longJsonContent = JSON.stringify({
  items: Array.from({ length: 80 }, (_, index) => ({ id: index, name: `workload-${index}` }))
});

const renderResponseTools = (entryIndex = 0): ReturnType<typeof render> =>
  render(
    <Provider store={store}>
      <ResponseTools entryIndex={entryIndex} />
    </Provider>
  );

const addTool = (toolID: string, tool: Record<string, unknown>): void => {
  store.dispatch(ChatAIActions.setChatHistoryUpdateTool({ id: ENTRY_ID, toolID, tool: tool as any }));
};

describe('ResponseTools', () => {
  beforeEach(() => {
    store.dispatch(ChatAIActions.setChatHistoryClear());
    store.dispatch(
      ChatAIActions.setChatHistoryAdd({
        entry: { id: ENTRY_ID, who: 'ai', text: '', isStreaming: false, isCancelled: false, isTruncated: false }
      })
    );
    store.dispatch(ChatAIActions.clearOpenTool());
  });

  describe('markdown tool responses', () => {
    it('renders JSON tool output as markdown with retained styles', () => {
      addTool('t1', {
        name: 'get_pods',
        args: { namespace: 'bookinfo' },
        content: '{"pods":[{"name":"details-v1"}]}',
        status: 'success'
      });
      renderResponseTools();

      expect(screen.getByTestId('ai-tool-response-get_pods')).toBeInTheDocument();
      expect(screen.getByTestId('mock-tool-response')).toHaveAttribute('data-retain-styles', 'true');
      expect(screen.getByTestId('tool-response-body')).toBeInTheDocument();

      const body = screen.getByTestId('tool-body').textContent ?? '';
      expect(body).toContain('```json');
      expect(body).toContain('"namespace": "bookinfo"');
      expect(body).toContain('"name": "details-v1"');
    });

    it('does not show View full response when content fits the preview', () => {
      addTool('t1', {
        name: 'get_pods',
        args: {},
        content: '{"ok":true}',
        status: 'success'
      });
      renderResponseTools();

      expect(screen.queryByTestId('ai-tool-view-full-response-get_pods')).not.toBeInTheDocument();
      expect(formatToolPayloadLength(longJsonContent)).toBeGreaterThan(CONTENT_PREVIEW_CHARS);
    });

    it('shows View full response only when the JSON preview is truncated', () => {
      expect(formatToolPayloadLength(longJsonContent)).toBeGreaterThan(CONTENT_PREVIEW_CHARS);

      addTool('t1', {
        name: 'get_pods',
        args: {},
        content: longJsonContent,
        status: 'success'
      });
      renderResponseTools();

      const body = screen.getByTestId('tool-body').textContent ?? '';
      expect(body).toContain('…');
      expect(screen.getByTestId('tool-response-body')).toContainElement(
        screen.getByTestId('ai-tool-view-full-response-get_pods')
      );
    });

    it('renders a loading tool call for a running tool', () => {
      addTool('t1', { name: 'list_services', args: {}, content: '', isRunning: true });
      renderResponseTools();

      expect(screen.getByTestId('mock-tool-call')).toHaveAttribute('data-loading', 'true');
      expect(screen.getByTestId('mock-tool-call').textContent).toMatch(/list_services/);
    });

    it('does not show View full response for denied tools', () => {
      addTool('t1', {
        name: 'delete_ns',
        args: { ns: 'prod' },
        content: longJsonContent,
        isDenied: true
      });
      renderResponseTools();

      expect(screen.queryByTestId('ai-tool-view-full-response-delete_ns')).not.toBeInTheDocument();
    });
  });

  describe('details action', () => {
    it('opens the tool modal when View full response is clicked', () => {
      addTool('t1', { name: 'get_pods', args: {}, content: longJsonContent, status: 'success' });
      renderResponseTools();

      fireEvent.click(screen.getByTestId('ai-tool-view-full-response-get_pods'));

      const state = store.getState();
      expect(state.ai.chat.openTool.get('id')).toBe('t1');
      expect(state.ai.chat.openTool.get('chatEntryIndex')).toBe(0);
    });
  });
});

const formatToolPayloadLength = (content: string): number => JSON.stringify(JSON.parse(content), null, 2).length;
