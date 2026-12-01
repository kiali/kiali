import React from 'react';
import type { Map as ImmutableMap, List as ImmutableList } from 'immutable';
import { ChatbotContent, MessageBox } from '@patternfly/chatbot';
import { Dropdown, DropdownItem, DropdownList, MenuToggle, type MenuToggleElement } from '@patternfly/react-core';
import { useDispatch, useSelector } from 'react-redux';
import type { KialiAppState } from 'store/Store';
import { EntryChat } from './EntryChat/EntryChat';
import { t } from 'utils/I18nUtils';
import { ChatAIActions } from 'actions/ChatAIActions';
import { useResolvedChatPrompts } from './hooks/useResolvedChatPrompts';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';

type ChatBotContentProps = {
  chatHistoryEndRef: React.RefObject<HTMLDivElement>;
};

const suggestedPromptsStyle = kialiStyle({
  display: 'flex',
  justifyContent: 'flex-start',
  paddingBlockEnd: PFSpacer.md,
  paddingBlockStart: PFSpacer.sm
});

export const ChatBotContent: React.FC<ChatBotContentProps> = ({ chatHistoryEndRef }) => {
  const dispatch = useDispatch();
  const [isPromptsOpen, setIsPromptsOpen] = React.useState(false);
  const chatHistory: ImmutableList<ImmutableMap<string, unknown>> = useSelector(
    (s: KialiAppState) => s.ai.chat.chatHistory
  );
  const resolvedPrompts = useResolvedChatPrompts();

  const selectPrompt = React.useCallback(
    (query: string) => {
      setIsPromptsOpen(false);
      dispatch(ChatAIActions.setChatContext(''));
      // Prompt.tsx applies reviewPromptBeforeSend: draft into input, or send immediately.
      dispatch(ChatAIActions.setPendingPrompt(query));
    },
    [dispatch]
  );

  return (
    <ChatbotContent>
      <MessageBox>
        {chatHistory.size === 0 && resolvedPrompts.length > 0 && (
          <div className={suggestedPromptsStyle} data-test="chatbot-starter-prompts">
            <Dropdown
              isOpen={isPromptsOpen}
              onOpenChange={setIsPromptsOpen}
              onSelect={(_event, value) => {
                if (typeof value === 'string') {
                  selectPrompt(value);
                }
              }}
              popperProps={{ appendTo: 'inline', position: 'start' }}
              toggle={(toggleRef: React.Ref<MenuToggleElement>) => (
                <MenuToggle
                  ref={toggleRef}
                  isExpanded={isPromptsOpen}
                  onClick={() => setIsPromptsOpen(open => !open)}
                  size="sm"
                  variant="secondary"
                >
                  {t('Suggested prompts')}
                </MenuToggle>
              )}
            >
              <DropdownList>
                {resolvedPrompts.map(prompt => (
                  <DropdownItem
                    description={
                      prompt.description ? t(prompt.description) : prompt.message ? t(prompt.message) : undefined
                    }
                    key={prompt.title}
                    value={prompt.query}
                  >
                    {t(prompt.title)}
                  </DropdownItem>
                ))}
              </DropdownList>
            </Dropdown>
          </div>
        )}
        {chatHistory.map((entry, i) => (
          <EntryChat entryIndex={i} key={(entry.get('id') as string) ?? `${entry.get('who')}-${entry.get('text')}`} />
        ))}
        <div ref={chatHistoryEndRef} />
      </MessageBox>
    </ChatbotContent>
  );
};
