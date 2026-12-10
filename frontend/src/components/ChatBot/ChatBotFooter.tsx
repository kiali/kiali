import React from 'react';
import { ChatbotFooter, ChatbotFootnote } from '@patternfly/chatbot';
import type { ChatbotFootnoteProps } from '@patternfly/chatbot';
import { FOOTNOTE_LABEL } from 'config/Constants';
import { NewChatModal } from './NewChat/NewChatModal';
import { Prompt } from './Prompt';

type ChatBotFooterProps = {
  isNewChatModalOpen: boolean;
  onConfirm: () => void;
  providerChanged: boolean;
  scrollIntoView: () => void;
  setIsNewChatModalOpen: (isOpen: boolean) => void;
};

const footnoteProps: ChatbotFootnoteProps = {
  label: FOOTNOTE_LABEL
};

export const ChatBotFooter: React.FC<ChatBotFooterProps> = ({
  providerChanged,
  isNewChatModalOpen,
  setIsNewChatModalOpen,
  scrollIntoView,
  onConfirm
}) => {
  return (
    <ChatbotFooter>
      <Prompt scrollIntoView={scrollIntoView} />
      <ChatbotFootnote {...footnoteProps} />
      <NewChatModal
        providerChanged={providerChanged}
        isOpen={isNewChatModalOpen}
        onClose={() => setIsNewChatModalOpen(false)}
        onConfirm={onConfirm}
      />
    </ChatbotFooter>
  );
};
