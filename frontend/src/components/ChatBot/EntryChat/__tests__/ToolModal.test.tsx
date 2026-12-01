import { fireEvent, render, screen } from '@testing-library/react';
import { Provider } from 'react-redux';
import { store } from 'store/ConfigStore';
import { ChatAIActions } from 'actions/ChatAIActions';
import { ToolModal } from '../ToolModal';

rstest.mock('@patternfly/chatbot', () => {
  const ReactModule = require('react');
  return {
    MarkdownContent: ({ content, shouldRetainStyles }: { content?: string; shouldRetainStyles?: boolean }) =>
      ReactModule.createElement(
        'pre',
        {
          'data-retain-styles': shouldRetainStyles ? 'true' : undefined,
          'data-test': 'mock-markdown-content'
        },
        content
      )
  };
});

const ENTRY_ID = 'modal-test-entry';

const renderToolModal = (): ReturnType<typeof render> =>
  render(
    <Provider store={store}>
      <ToolModal />
    </Provider>
  );

const setupEntry = (): void => {
  store.dispatch(ChatAIActions.setChatHistoryClear());
  store.dispatch(
    ChatAIActions.setChatHistoryAdd({
      entry: { id: ENTRY_ID, who: 'ai', text: '', isStreaming: false, isCancelled: false, isTruncated: false }
    })
  );
};

const openTool = (toolID: string, tool: Record<string, unknown>): void => {
  store.dispatch(ChatAIActions.setChatHistoryUpdateTool({ id: ENTRY_ID, toolID, tool: tool as any }));
  store.dispatch(ChatAIActions.setOpenTool({ chatEntryIndex: 0, id: toolID }));
};

describe('ToolModal', () => {
  beforeEach(() => {
    setupEntry();
    store.dispatch(ChatAIActions.clearOpenTool());
  });

  it('renders nothing when no tool is open', () => {
    const { container } = renderToolModal();
    expect(container.firstChild).toBeNull();
  });

  it('renders the full JSON response as markdown with retained styles', () => {
    openTool('tool-1', {
      name: 'get_pods',
      args: { namespace: 'bookinfo' },
      content: '{"pods":[{"name":"details-v1"}]}',
      status: 'success'
    });
    renderToolModal();

    expect(screen.getByTestId('ai-tool-modal')).toBeInTheDocument();
    expect(screen.getByTestId('ai-tool-full-response')).toBeInTheDocument();
    expect(screen.getByTestId('mock-markdown-content')).toHaveAttribute('data-retain-styles', 'true');

    const markdown = screen.getByTestId('mock-markdown-content').textContent ?? '';
    expect(markdown).toContain('```json');
    expect(markdown).toContain('"namespace": "bookinfo"');
    expect(markdown).toContain('"name": "details-v1"');
    expect(markdown).not.toContain('…');
  });

  it('shows structured content as full JSON markdown when content is empty', () => {
    openTool('tool-structured', {
      name: 'get_service',
      args: {},
      content: '',
      status: 'success',
      structuredContent: { name: 'productpage', namespace: 'bookinfo' }
    });
    renderToolModal();

    const markdown = screen.getByTestId('mock-markdown-content').textContent ?? '';
    expect(markdown).toContain('"name": "productpage"');
    expect(markdown).toContain('"namespace": "bookinfo"');
  });

  it('dispatches clearOpenTool when the modal is closed', () => {
    openTool('tool-close', { name: 'get_pods', args: {}, content: '{"ok":true}', status: 'success' });
    renderToolModal();

    fireEvent.click(screen.getByRole('button', { name: /close/i }));

    const state = store.getState();
    expect(state.ai.chat.openTool.get('id')).toBeNull();
    expect(state.ai.chat.openTool.get('chatEntryIndex')).toBeNull();
  });
});
