import type { Map as ImmutableMap } from 'immutable';
import * as React from 'react';
import { useDispatch, useSelector } from 'react-redux';
import { MarkdownContent } from '@patternfly/chatbot';
import { Modal, ModalBody, ModalHeader } from '@patternfly/react-core';
import type { KialiAppState } from 'store/Store';
import type { Tool } from 'types/Chatbot';
import { ChatAIActions } from 'actions/ChatAIActions';
import { t } from 'utils/I18nUtils';
import { buildToolResponseMarkdown } from './toolResponseMarkdown';

export const ToolModal: React.FC = () => {
  const dispatch = useDispatch();

  const toolMap: ImmutableMap<string, unknown> = useSelector((state: KialiAppState) => {
    const openTool = state.ai.chat.openTool as any;
    return state.ai.chat.chatHistory.getIn([openTool.get('chatEntryIndex'), 'tools', openTool.get('id')]);
  }) as ImmutableMap<string, unknown>;

  const onClose = React.useCallback(() => {
    dispatch(ChatAIActions.clearOpenTool());
  }, [dispatch]);

  if (!toolMap) {
    return null;
  }

  const tool = toolMap.toJS() as Tool;
  const markdown = buildToolResponseMarkdown(tool, false);

  return (
    <Modal data-test="ai-tool-modal" isOpen={true} onClose={onClose} width="80%">
      <ModalHeader title={t('Tool response: {{name}}', { name: tool.name })} />
      <ModalBody>
        {markdown ? (
          <div data-test="ai-tool-full-response">
            <MarkdownContent content={markdown} shouldRetainStyles />
          </div>
        ) : (
          <div data-test="ai-tool-full-response">{t('No output returned')}</div>
        )}
      </ModalBody>
    </Modal>
  );
};
