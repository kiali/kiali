import { Message, MessageDivider, type SourcesCardProps } from '@patternfly/chatbot';
import React from 'react';
import { useSelector } from 'react-redux';
import type { KialiAppState } from 'store/Store';
import type { ChatEntry, ReferencedDoc } from 'types/Chatbot';
import { writeMarkdownRichToClipboard } from 'utils/ClipboardUtils';
import { addWarning } from 'utils/AlertUtils';
import { Alert } from '@patternfly/react-core';
import { t } from 'utils/I18nUtils';
import { ResponseTools } from './ResponseTools';
import userAvatar from '../../../assets/img/kiali/ai/img_avatar-light.svg';
import aiAvatar from '../../../assets/img/kiali/ai/img-ai-lightbkg.svg';
import aiAvatarDark from '../../../assets/img/kiali/ai/img-ai-darkbkg.svg';
import { useKialiColorScheme } from 'utils/AppearanceUtils';
import { ColorScheme } from 'types/Common';
import { Actions } from './Actions';
import { ChatMessageMarkdown } from './ChatMessageMarkdown';

type EntryChatProps = {
  entryIndex: number;
};

export const EntryChat = React.memo(({ entryIndex }: EntryChatProps) => {
  const entryObject = useSelector((state: KialiAppState) => state.ai.chat.chatHistory.getIn([entryIndex])) as any;
  const entry = entryObject.toJS() as ChatEntry;
  const isDarkTheme = useKialiColorScheme() === ColorScheme.DARK;

  if (entry.who === 'user' && entry.hidden) {
    return null;
  }

  if (entry.who === 'divider') {
    const modeLabel = entry.mode === 'ask' ? t('Ask') : t('Troubleshoot');
    return (
      <div data-test="chatbot-mode-divider">
        <MessageDivider content={t('New conversation mode: {{mode}}', { mode: modeLabel })} />
      </div>
    );
  }

  if (entry.who === 'ai') {
    let sources: SourcesCardProps | undefined;
    if (Array.isArray(entry.references) && entry.references.length > 0) {
      const references: ReferencedDoc[] = entry.references.filter(
        r => r && typeof r.doc_title === 'string' && typeof r.doc_url === 'string' && r.doc_url.startsWith('http')
      );
      if (references.length > 0) {
        sources = {
          sources: references.map(r => ({
            isExternal: true,
            title: r.doc_title,
            link: r.doc_url
          }))
        };
      }
    }
    const hasActions = entry.actions && entry.actions.length > 0;

    // Markdown safe content
    const safeContent = typeof entry.text === 'string' ? entry.text : entry.text ? String(entry.text) : '';
    // Copy is offered only when there is text to copy.
    const actions =
      entry.error || !safeContent.trim()
        ? undefined
        : {
            copy: {
              onClick: async () => {
                const success = await writeMarkdownRichToClipboard(safeContent);
                if (!success) {
                  addWarning(t('Unable to copy to clipboard.'));
                }
              }
            }
          };
    const isEmptyAnswer =
      !safeContent.trim() &&
      !hasActions &&
      !entry.isStreaming &&
      !entry.error &&
      !entry.isCancelled &&
      !entry.isTruncated;
    const markdownContent = safeContent ? (
      <ChatMessageMarkdown
        content={safeContent}
        codeBlockProps={{}}
        hasNavigationActions={entry.actions?.some(action => action.kind === 'navigation')}
        openLinkInNewTab={true}
      />
    ) : null;
    const truncatedAlert = entry.isTruncated ? (
      <Alert
        isInline
        isPlain
        title={
          safeContent
            ? t('Response truncated due to output length limit.')
            : t('Response could not be generated within the output length limit.')
        }
        variant="warning"
      />
    ) : null;

    return (
      <Message
        actions={actions}
        avatar={isDarkTheme ? aiAvatarDark : aiAvatar}
        avatarProps={{ size: 'sm' }}
        codeBlockProps={{ isExpandable: true }}
        content={markdownContent ? undefined : safeContent}
        data-test="kiali__chat-entry-ai"
        extraContent={{
          ...(markdownContent ? { beforeMainContent: markdownContent } : {}),
          afterMainContent: (
            <>
              {entry.error && (
                <Alert
                  isExpandable={!!entry.error.moreInfo}
                  isInline
                  title={entry.error.moreInfo ? entry.error.message : t('Error querying Kiali AI')}
                  variant="danger"
                >
                  {entry.error.moreInfo ? entry.error.moreInfo : entry.error.message}
                </Alert>
              )}
              {entry.isCancelled && <Alert isInline isPlain title={t('Cancelled')} variant="info" />}
              {truncatedAlert}
              {isEmptyAnswer && <Alert isInline isPlain title={t('No answer was returned.')} variant="info" />}
              {entry.tools && <ResponseTools entryIndex={entryIndex} />}
              {hasActions && <Actions entryIndex={entryIndex} />}
            </>
          )
        }}
        hasRoundAvatar={false}
        isCompact
        isLoading={entry.isStreaming && !entry.isCancelled && !entry.error && !safeContent}
        name="Kiali AI"
        // eslint-disable-next-line jsx-a11y/aria-role
        role="bot"
        sources={sources}
        timestamp=" "
      />
    );
  }

  if (entry.who === 'user') {
    return (
      <Message
        avatar={userAvatar}
        avatarProps={{ size: 'sm' }}
        data-test="kiali__chat-entry-user"
        extraContent={{
          afterMainContent: (
            <>
              <div>{entry.text}</div>
            </>
          )
        }}
        hasRoundAvatar={false}
        isCompact
        name={t('You')}
        // eslint-disable-next-line jsx-a11y/aria-role
        role="user"
        timestamp=" "
      />
    );
  }
  return null;
});
EntryChat.displayName = 'EntryChat';
