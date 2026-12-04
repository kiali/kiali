import React from 'react';
import { Button, ButtonVariant, Tooltip } from '@patternfly/react-core';
import { ChatbotHeader, ChatbotHeaderActions, ChatbotHeaderTitle } from '@patternfly/chatbot';
import { TrashIcon, WindowMinimizeIcon } from '@patternfly/react-icons';
import { useKialiSelector } from 'hooks/redux';
import { kialiStyle } from 'styles/StyleUtils';
import { PFFontWeight } from 'styles/PfTypography';
import { t } from 'utils/I18nUtils';
import { ChatBotSettings } from './ChatBotSettings';

type ChatBotHeaderProps = {
  onCloseChat: () => void;
  onNewChat: () => void;
  onSelectProviderModel: (
    _event: React.MouseEvent<Element, MouseEvent> | undefined,
    value: string | number | undefined
  ) => void;
};

const headerStyle = kialiStyle({
  alignItems: 'center',
  backgroundColor: 'transparent',
  minHeight: 0,
  paddingBlock: 'var(--pf-t--global--spacer--sm)',
  paddingInline: 'var(--pf-t--global--spacer--md)'
});

const titleRowStyle = kialiStyle({
  alignItems: 'baseline',
  display: 'flex',
  flexWrap: 'wrap',
  gap: 'var(--pf-t--global--spacer--sm)',
  margin: 0
});

const titleStyle = kialiStyle({
  color: 'var(--pf-t--global--color--brand--default)',
  fontSize: 'var(--pf-t--global--font--size--lg)',
  fontWeight: PFFontWeight.HeadingBold,
  lineHeight: 'var(--pf-t--global--font--line-height--heading)',
  margin: 0
});

const usingModelStyle = kialiStyle({
  color: 'var(--pf-t--global--text--color--subtle)',
  fontSize: 'var(--pf-t--global--font--size--sm)',
  fontWeight: PFFontWeight.BodyDefault,
  lineHeight: 'var(--pf-t--global--font--line-height--body)',
  margin: 0,
  whiteSpace: 'nowrap'
});

const usingModelEmphasisStyle = kialiStyle({
  fontWeight: PFFontWeight.HeadingBold
});

export const ChatBotHeader: React.FC<ChatBotHeaderProps> = ({ onCloseChat, onNewChat, onSelectProviderModel }) => {
  const selectedModel = useKialiSelector(state => state.ai.chat.selectedModel);
  const selectedProvider = useKialiSelector(state => state.ai.chat.selectedProvider);

  return (
    <ChatbotHeader className={headerStyle}>
      <ChatbotHeaderTitle>
        <h1 className={titleRowStyle}>
          <span className={titleStyle}>{t('Kiali Chat')}</span>
          {selectedModel && selectedProvider ? (
            <span className={usingModelStyle} data-test="chatbot-using-model">
              {selectedProvider.toLowerCase() === 'lightspeed' ? (
                <span className={usingModelEmphasisStyle}>{selectedProvider}</span>
              ) : (
                <>
                  <span className={usingModelEmphasisStyle}>{selectedModel}</span>
                  {' ('}
                  <span className={usingModelEmphasisStyle}>{selectedProvider}</span>)
                </>
              )}
            </span>
          ) : null}
        </h1>
      </ChatbotHeaderTitle>
      <ChatbotHeaderActions>
        <Tooltip content={t('Clear chat')}>
          <Button
            aria-label={t('Clear chat')}
            variant={ButtonVariant.plain}
            size="sm"
            icon={<TrashIcon />}
            onClick={onNewChat}
          />
        </Tooltip>
        <ChatBotSettings onSelectProviderModel={onSelectProviderModel} />
        <Tooltip content={t('Minimize')}>
          <Button
            aria-label={t('Minimize')}
            variant={ButtonVariant.plain}
            size="sm"
            icon={<WindowMinimizeIcon />}
            onClick={onCloseChat}
            data-test="chatbot-minimize"
          />
        </Tooltip>
      </ChatbotHeaderActions>
    </ChatbotHeader>
  );
};
