import { Message, MessageDivider, type SourcesCardProps } from '@patternfly/chatbot';
import React from 'react';
import { useDispatch, useSelector } from 'react-redux';
import type { KialiAppState } from 'store/Store';
import type { ChatEntry, ReferencedDoc } from 'types/Chatbot';
import { writeMarkdownRichToClipboard } from 'utils/ClipboardUtils';
import { addWarning } from 'utils/AlertUtils';
import {
  Alert,
  Button,
  ButtonVariant,
  Card,
  CardBody,
  CardFooter,
  CardHeader,
  CardTitle,
  Icon,
  Tooltip
} from '@patternfly/react-core';
import { InfoCircleIcon, SearchIcon } from '@patternfly/react-icons';
import { t } from 'utils/I18nUtils';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import { ResponseTools } from './ResponseTools';
import { Actions } from './Actions';
import { ChatMessageMarkdown } from './ChatMessageMarkdown';
import { ChatAIActions } from 'actions/ChatAIActions';

type EntryChatProps = {
  entryIndex: number;
};

/** Left-aligned AI replies: full-width text without the user bubble treatment. */
const aiMessageStyle = kialiStyle({
  $nest: {
    '& .pf-chatbot__message-contents': {
      maxWidth: '100%'
    },
    '& .pf-chatbot__message-and-actions': {
      width: '100%'
    }
  }
});

const confirmCardStyle = kialiStyle({
  marginBlockStart: PFSpacer.md,
  maxWidth: '28rem',
  width: '100%'
});

const confirmFooterStyle = kialiStyle({
  display: 'flex',
  flexWrap: 'wrap',
  gap: PFSpacer.md
});

const promptTooltipStyle = kialiStyle({
  maxWidth: '24rem',
  whiteSpace: 'pre-wrap',
  wordBreak: 'break-word'
});

export const EntryChat = React.memo(({ entryIndex }: EntryChatProps) => {
  const dispatch = useDispatch();
  const entryObject = useSelector((state: KialiAppState) => state.ai.chat.chatHistory.getIn([entryIndex])) as any;
  const entry = entryObject.toJS() as ChatEntry;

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
    const confirmPrompt = entry.confirmPrompt;
    const isAwaitingConfirm = Boolean(entry.awaitingConfirm && confirmPrompt);
    const hideCopy = Boolean(entry.suppressCopy || isAwaitingConfirm || entry.deepThinking?.isLoading);

    const startInvestigation = (): void => {
      if (!confirmPrompt) {
        return;
      }
      dispatch(
        ChatAIActions.setPendingPrompt({
          forceSend: true,
          hideUser: true,
          interactionMode: 'troubleshoot',
          reuseEntryId: entry.id,
          text: confirmPrompt
        })
      );
    };

    const cancelInvestigation = (): void => {
      dispatch(
        ChatAIActions.setChatHistoryUpdateById({
          id: entry.id,
          entry: {
            awaitingConfirm: false,
            confirmPrompt: undefined,
            suppressCopy: true,
            text: t('Okay — we will not start the investigation.')
          }
        })
      );
    };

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

    const safeContent = typeof entry.text === 'string' ? entry.text : entry.text ? String(entry.text) : '';
    const actions =
      hideCopy || entry.error || !safeContent.trim()
        ? undefined
        : {
            copy: {
              onClick: async () => {
                const copyText = entry.deepThinking?.body?.trim() ? entry.deepThinking.body : safeContent;
                const success = await writeMarkdownRichToClipboard(copyText);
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
      !entry.isTruncated &&
      !isAwaitingConfirm &&
      !entry.deepThinking?.body;
    // Only route through deep-thinking layout when it is an active troubleshoot thinking card.
    const hasDeepThinkingCard = Boolean(
      entry.deepThinking?.isLoading || entry.deepThinking?.body || entry.deepThinking?.toggleContent
    );
    const showMainMarkdown = Boolean(safeContent && !isAwaitingConfirm && !hasDeepThinkingCard);
    const markdownContent = showMainMarkdown ? (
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
          safeContent || entry.deepThinking?.body
            ? t('Response truncated due to output length limit.')
            : t('Response could not be generated within the output length limit.')
        }
        variant="warning"
      />
    ) : null;

    const deepThinkingBody = entry.deepThinking?.body ? (
      <ChatMessageMarkdown content={entry.deepThinking.body} codeBlockProps={{}} openLinkInNewTab={true} />
    ) : undefined;

    return (
      <Message
        actions={actions}
        className={aiMessageStyle}
        codeBlockProps={{ isExpandable: true }}
        content={markdownContent || isAwaitingConfirm || hasDeepThinkingCard ? undefined : safeContent}
        data-test="kiali__chat-entry-ai"
        deepThinking={
          hasDeepThinkingCard
            ? {
                body: deepThinkingBody ?? entry.deepThinking?.body,
                isBodyMarkdown: false,
                isDefaultExpanded: Boolean(entry.deepThinking?.body),
                isLoading: Boolean(entry.deepThinking?.isLoading),
                subheading: entry.deepThinking?.subheading,
                toggleContent: entry.deepThinking?.toggleContent ?? t('Thinking...')
              }
            : undefined
        }
        extraContent={{
          ...(isAwaitingConfirm
            ? {}
            : markdownContent
              ? { beforeMainContent: markdownContent }
              : hasDeepThinkingCard
                ? { beforeMainContent: <div>{safeContent}</div> }
                : {}),
          afterMainContent: (
            <>
              {isAwaitingConfirm && (
                <Card className={confirmCardStyle} data-test="chatbot-troubleshoot-confirm" isCompact>
                  <CardHeader
                    actions={{
                      actions: (
                        <Tooltip content={<div className={promptTooltipStyle}>{confirmPrompt}</div>} position="top">
                          <Button
                            aria-label={t('Show investigation details')}
                            icon={<InfoCircleIcon />}
                            variant={ButtonVariant.plain}
                          />
                        </Tooltip>
                      )
                    }}
                  >
                    <Icon size="2xl">
                      <SearchIcon />
                    </Icon>
                  </CardHeader>
                  <CardTitle>{t('Start investigation')}</CardTitle>
                  <CardBody>{safeContent}</CardBody>
                  <CardFooter>
                    <div className={confirmFooterStyle}>
                      <Button isInline onClick={startInvestigation} variant={ButtonVariant.link}>
                        {t('Start')}
                      </Button>
                      <Button isInline onClick={cancelInvestigation} variant={ButtonVariant.link}>
                        {t('Cancel')}
                      </Button>
                    </div>
                  </CardFooter>
                </Card>
              )}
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
        isAvatarHidden
        isCompact
        isLoading={entry.isStreaming && !entry.isCancelled && !entry.error && !safeContent && !entry.deepThinking}
        isMetadataVisible={false}
        // eslint-disable-next-line jsx-a11y/aria-role
        role="bot"
        sources={sources}
      />
    );
  }

  if (entry.who === 'user') {
    return (
      <Message
        alignment="end"
        content={entry.text}
        data-test="kiali__chat-entry-user"
        isAvatarHidden
        isCompact
        isMarkdownDisabled
        isMetadataVisible={false}
        // eslint-disable-next-line jsx-a11y/aria-role
        role="user"
      />
    );
  }
  return null;
});
EntryChat.displayName = 'EntryChat';
