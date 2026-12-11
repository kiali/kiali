import { ChatAIActions } from 'actions/ChatAIActions';
import React from 'react';
import { useSelector } from 'react-redux';
import type { KialiAppState } from 'store/Store';
import * as API from '../../services/Api';
import { throttle, uniqueId } from 'lodash-es';
import { Map as ImmutableMap } from 'immutable';
import { useDispatch } from 'react-redux';
import type { ChatEntry, ChatInteractionMode, ChatRequest, Tool } from 'types/Chatbot';
import { getFetchErrorMessage } from './error';
import { MessageBar } from '@patternfly/chatbot';
import { ToolModal } from './EntryChat/ToolModal';
import { useLocationContext } from './hooks/useLocationContext';
import { router } from 'app/History';
import { dispatchAIResponseReceived } from 'utils/aiEvents';
import { Switch } from '@patternfly/react-core';
import { t as translate, useKialiTranslation } from 'utils/I18nUtils';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import { namespacesToString } from 'types/Namespace';
import { activeNamespacesSelector } from 'store/Selectors';
import { useChatResourceHealth } from './hooks/useChatResourceHealth';
import { buildPageContext, formatChatRequestQuery } from './pageContext';
import { buildPromptContext, enrichPromptContext } from './promptContext';
import { getChatSessionSignal } from 'services/ChatSession';

type PromptProps = {
  scrollIntoView: () => void;
};

const modeSwitchRowStyle = kialiStyle({
  alignItems: 'center',
  display: 'flex',
  justifyContent: 'flex-start',
  marginTop: PFSpacer.sm
});

export const Prompt = React.memo(({ scrollIntoView }: PromptProps) => {
  const { t } = useKialiTranslation();
  const dispatch = useDispatch();
  const [validated, setValidated] = React.useState<'default' | 'error'>('default');

  const chatHistory = useSelector((s: KialiAppState) => s.ai.chat.chatHistory);
  const query: string = useSelector((s: KialiAppState) => s.ai.chat.query);
  const pendingPrompt = useSelector((s: KialiAppState) => s.ai.chat.pendingPrompt);
  const conversationID: string = useSelector((s: KialiAppState) => s.ai.chat.conversationID);
  const selectedProvider: string = useSelector((s: KialiAppState) => s.ai.chat.selectedProvider);
  const selectedModel: string = useSelector((s: KialiAppState) => s.ai.chat.selectedModel);
  const alwaysNavigate = useSelector((s: KialiAppState) => s.ai.chat.alwaysNavigate);
  const reviewPromptBeforeSend = useSelector((s: KialiAppState) => s.ai.chat.reviewPromptBeforeSend);
  const interactionMode = useSelector((s: KialiAppState) => s.ai.chat.interactionMode);
  const chatContext = useSelector((s: KialiAppState) => s.ai.chat.chatContext);

  const [streamController, setStreamController] = React.useState(() => new AbortController());
  const isStreaming = !!chatHistory.last()?.get('isStreaming');
  // Mode-crossing InteractAI drafts must not delete the backend conversation until send.
  const deferredConversationRestartRef = React.useRef(false);
  // Troubleshoot Thinking card: stop loading on user cancel and drop trailing token flushes.
  const thinkStartedAtRef = React.useRef<number | null>(null);
  const cancelStreamTokensRef = React.useRef<(() => void) | null>(null);

  const textareaRef = React.useRef<HTMLTextAreaElement>(null);
  const promptTextareaMaxHeightPx = React.useMemo(() => {
    const rootFontSize = parseFloat(getComputedStyle(document.documentElement).fontSize);
    return 8 * (Number.isFinite(rootFontSize) ? rootFontSize : 16);
  }, []);

  const syncMessageBarTextareaLayout = React.useCallback(
    (field: HTMLTextAreaElement | null): void => {
      if (!field) {
        return;
      }

      const wrapper = field.parentElement;

      // Empty state: match MessageBar setInitialLineHeight so the placeholder
      // stays vertically centered with the send button (margin-top: 1rem).
      if (field.value.trim().length === 0) {
        field.style.setProperty('line-height', '1rem');
        field.style.removeProperty('height');
        field.style.overflowY = 'hidden';
        wrapper?.style.setProperty('margin-top', '1rem');
        wrapper?.style.setProperty('margin-bottom', '0');
        wrapper?.style.setProperty('height', 'inherit');
        return;
      }

      // With content, drop the empty-state top margin so typed text stays
      // aligned with the send button instead of sitting at the bottom.
      field.style.removeProperty('line-height');
      wrapper?.style.setProperty('margin-top', '0');
      wrapper?.style.setProperty('margin-bottom', '0');
      wrapper?.style.removeProperty('height');
      field.style.height = '0px';
      const nextHeight = Math.min(field.scrollHeight, promptTextareaMaxHeightPx);
      field.style.height = `${nextHeight}px`;
      field.style.overflowY = field.scrollHeight > promptTextareaMaxHeightPx ? 'auto' : 'hidden';
    },
    [promptTextareaMaxHeightPx]
  );

  // MessageBar manages its own internal state and only uses `value` as
  // initial state, so we need to sync the textarea when Redux query
  // changes externally (e.g. welcome prompt click).
  React.useLayoutEffect(() => {
    if (textareaRef.current && textareaRef.current.value !== query) {
      const nativeInputValueSetter = Object.getOwnPropertyDescriptor(
        window.HTMLTextAreaElement.prototype,
        'value'
      )?.set;
      nativeInputValueSetter?.call(textareaRef.current, query);
      textareaRef.current.dispatchEvent(new Event('input', { bubbles: true }));
      const end = query.length;
      textareaRef.current.setSelectionRange(end, end);
    }
    const field = textareaRef.current;
    requestAnimationFrame(() => syncMessageBarTextareaLayout(field));
  }, [query, syncMessageBarTextareaLayout]);

  const activeNamespaces = useSelector(activeNamespacesSelector);
  const [kind, name, namespace, istio, clusterName] = useLocationContext();
  const promptContext = React.useMemo(
    () =>
      enrichPromptContext(
        buildPromptContext(kind, name, namespace, istio, clusterName),
        activeNamespaces.length > 0 ? namespacesToString(activeNamespaces) : ''
      ),
    [activeNamespaces, kind, name, namespace, istio, clusterName]
  );
  const resourceHealthStatus = useChatResourceHealth(promptContext);
  const pageContext = React.useMemo(
    () => buildPageContext(kind, name, namespace, istio, clusterName, resourceHealthStatus),
    [kind, name, namespace, istio, clusterName, resourceHealthStatus]
  );
  const onChange = React.useCallback(
    (_e: React.SyntheticEvent, value: string) => {
      if (value.trim().length > 0) {
        setValidated('default');
      }
      // Health-history supplemental context is only valid for the pre-filled prompt.
      // Clear it as soon as the user edits or clears that text.
      if (chatContext && value !== query) {
        dispatch(ChatAIActions.setChatContext(''));
      }
      dispatch(ChatAIActions.setQuery(value));
      requestAnimationFrame(() => syncMessageBarTextareaLayout(textareaRef.current));
    },
    [chatContext, dispatch, query, syncMessageBarTextareaLayout]
  );

  // Wipe local history and delete the backend conversation for a mode boundary.
  // Preserve chatContext — callers (e.g. HealthHistory) attach hidden MCP guidance that
  // must survive the mode switch until the drafted prompt is actually sent.
  const wipeConversationForMode = React.useCallback(
    (mode: ChatInteractionMode): void => {
      const preservedContext = chatContext;
      streamController.abort();
      if (conversationID !== '') {
        API.deleteChatConversations(conversationID).catch(() => {});
      }
      dispatch(ChatAIActions.setConversationID({ id: undefined }));
      dispatch(ChatAIActions.setChatHistoryClear());
      if (preservedContext) {
        dispatch(ChatAIActions.setChatContext(preservedContext));
      }
      dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: uniqueId('ChatDivider_'),
            mode,
            who: 'divider'
          }
        })
      );
    },
    [chatContext, conversationID, dispatch, streamController]
  );

  // A mode change cannot continue the previous backend conversation.
  const restartConversationForMode = React.useCallback(
    (mode: ChatInteractionMode): boolean => {
      deferredConversationRestartRef.current = false;
      if (mode === interactionMode) {
        return false;
      }
      if (chatHistory.size === 0) {
        dispatch(ChatAIActions.setInteractionMode({ interactionMode: mode }));
        return false;
      }
      wipeConversationForMode(mode);
      dispatch(ChatAIActions.setInteractionMode({ interactionMode: mode }));
      return true;
    },
    [chatHistory.size, dispatch, interactionMode, wipeConversationForMode]
  );

  const submitQuery = React.useCallback(
    (
      message: string,
      options?: {
        conversationId?: string;
        hideUser?: boolean;
        interactionMode?: ChatInteractionMode;
        reuseEntryId?: string;
      }
    ) => {
      const text = message.trim();
      if (!text) {
        return;
      }
      const mode = options?.interactionMode ?? interactionMode;
      if (options?.interactionMode && options.interactionMode !== interactionMode) {
        dispatch(ChatAIActions.setInteractionMode({ interactionMode: options.interactionMode }));
      }
      let requestConversationId = options?.conversationId !== undefined ? options.conversationId : conversationID;
      if (deferredConversationRestartRef.current) {
        deferredConversationRestartRef.current = false;
        wipeConversationForMode(mode);
        requestConversationId = '';
      }
      // Keep the investigation prompt out of the visible transcript when launched from confirm.
      if (!options?.hideUser) {
        dispatch(
          ChatAIActions.setChatHistoryAdd({
            entry: {
              id: uniqueId('ChatEntry_'),
              text,
              who: 'user'
            }
          })
        );
      }
      const isTroubleshoot = mode === 'troubleshoot';
      const thinkStartedAt = Date.now();
      thinkStartedAtRef.current = thinkStartedAt;
      const startingEntry: Extract<ChatEntry, { who: 'ai' }> = {
        actions: [],
        id: options?.reuseEntryId ?? uniqueId('ChatEntry_'),
        isCancelled: false,
        isStreaming: true,
        isTruncated: false,
        references: [],
        text: isTroubleshoot ? translate('Starting the investigation...') : '',
        tools: ImmutableMap<string, Tool>(),
        who: 'ai',
        ...(isTroubleshoot
          ? {
              awaitingConfirm: false,
              confirmPrompt: undefined,
              deepThinking: {
                isLoading: true,
                toggleContent: translate('Thinking...')
              },
              suppressCopy: true
            }
          : {})
      };
      const chatEntryID = startingEntry.id;
      if (options?.reuseEntryId) {
        // Replace the confirm card in place so the analyze text does not linger.
        dispatch(
          ChatAIActions.setChatHistoryUpdateById({
            id: chatEntryID,
            entry: startingEntry
          })
        );
      } else {
        dispatch(ChatAIActions.setChatHistoryAdd({ entry: startingEntry }));
      }
      scrollIntoView();

      const request: ChatRequest = {
        conversation_id: requestConversationId,
        interaction_mode: mode,
        query: formatChatRequestQuery(text, pageContext, chatContext)
      };

      // Keep prior deep-thinking output on failure/cancel; only clear the card when nothing was streamed yet.
      const troubleshootErrorDeepThinking = (
        body?: string,
        options?: { includeThoughtTime?: boolean }
      ): Partial<{
        deepThinking: { body: string; isLoading: false; subheading: string; toggleContent: string };
        suppressCopy: false;
      }> => {
        if (!isTroubleshoot) {
          return {};
        }
        const trimmed = body?.trim() ?? '';
        if (trimmed) {
          const thoughtSeconds = Math.max(1, Math.round((Date.now() - thinkStartedAt) / 1000));
          return {
            deepThinking: {
              body: trimmed,
              isLoading: false,
              subheading: options?.includeThoughtTime
                ? translate('Thought for {{seconds}} seconds', { seconds: thoughtSeconds })
                : '',
              toggleContent: translate('Show thinking')
            },
            suppressCopy: false
          };
        }
        return {
          deepThinking: { body: '', isLoading: false, subheading: '', toggleContent: '' }
        };
      };

      let responseText = '';
      const session = getChatSessionSignal();
      const streamResponse = async (): Promise<void> => {
        const controller = new AbortController();
        setStreamController(controller);
        const signal = AbortSignal.any([session, controller.signal]);
        const response = await API.postChatAI(selectedProvider, selectedModel, request, signal);
        signal.throwIfAborted();

        // Problem with the Fetch
        if (response.status !== 200) {
          dispatch(
            ChatAIActions.setChatHistoryUpdateById({
              id: chatEntryID,
              entry: {
                ...troubleshootErrorDeepThinking(),
                error: getFetchErrorMessage({ response }),
                who: 'ai',
                isStreaming: false,
                isTruncated: false
              }
            })
          );
          return;
        }
        // Continue streaming the response
        const reader = response.body?.getReader();
        const decoder = new TextDecoder();

        // Throttle response text updates to prevent excessive re-renders during streaming
        const dispatchTokens = throttle(
          (streamText: string) => {
            if (signal.aborted) {
              return;
            }
            dispatch(
              ChatAIActions.setChatHistoryUpdateById({
                entry: isTroubleshoot
                  ? {
                      // Keep the main message as the starting line; stream into deep-thinking body.
                      deepThinking: {
                        body: streamText,
                        isLoading: true,
                        toggleContent: translate('Thinking...')
                      },
                      text: translate('Starting the investigation...')
                    }
                  : {
                      text: streamText
                    },
                id: chatEntryID
              })
            );
          },
          100,
          { leading: false, trailing: true }
        );
        cancelStreamTokensRef.current = () => dispatchTokens.cancel?.();

        // Use buffer because long strings (e.g. tool call output) may be split into multiple chunks
        let buffer = '';

        // Manage Tools
        const toolKeyToID = new Map<string, string>();
        const makeToolKey = (toolName: string, args: unknown): string => `${toolName}:${JSON.stringify(args)}`;

        while (true) {
          const { value, done } = (await reader?.read()) ?? { value: null, done: true };
          signal.throwIfAborted();
          if (done) {
            break;
          }
          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          // Keep last line in buffer for next
          buffer = lines.pop() ?? '';

          for (const chunk of lines.filter(s => s.startsWith('data: '))) {
            const line = chunk.slice(5).trim();
            let json;
            try {
              json = JSON.parse(line);
            } catch (error) {
              console.error(`Failed to parse JSON string "${line}"`, error);
              continue;
            }
            if (json && json.event && json.data) {
              if (json.event === 'start') {
                dispatch(ChatAIActions.setConversationID({ id: json.data.conversation_id }));
              } else if (json.event === 'token') {
                responseText += json.data.token;
                dispatchTokens(responseText);
              } else if (json.event === 'end') {
                dispatchTokens(responseText);
                dispatchTokens.flush();
                const actions = json.data.actions ?? [];
                const thoughtSeconds = Math.max(1, Math.round((Date.now() - thinkStartedAt) / 1000));
                dispatch(
                  ChatAIActions.setChatHistoryUpdateById({
                    entry: {
                      actions,
                      ...(isTroubleshoot
                        ? {
                            deepThinking: {
                              body: responseText,
                              isLoading: false,
                              subheading: translate('Thought for {{seconds}} seconds', {
                                seconds: thoughtSeconds
                              }),
                              toggleContent: translate('Show thinking')
                            },
                            suppressCopy: false,
                            text: translate('Starting the investigation...')
                          }
                        : {}),
                      isStreaming: false,
                      isTruncated: json.data.truncated === true,
                      references: json.data.referenced_documents
                    },
                    id: chatEntryID
                  })
                );
                if (alwaysNavigate) {
                  const navigationAction = actions.find((action: { kind: string }) => action.kind === 'navigation');
                  if (navigationAction) {
                    router.navigate(navigationAction.payload);
                  }
                }
              } else if (json.event === 'tool_call') {
                const { args, id, name: toolName } = json.data;
                toolKeyToID.set(makeToolKey(toolName, args), id);
                dispatch(
                  ChatAIActions.setChatHistoryUpdateTool({
                    id: chatEntryID,
                    tool: {
                      args,
                      isRunning: true,
                      name: toolName
                    },
                    toolID: id
                  })
                );
              } else if (json.event === 'tool_result') {
                const { content, id, status } = json.data;
                dispatch(
                  ChatAIActions.setChatHistoryUpdateTool({
                    id: chatEntryID,
                    tool: {
                      content,
                      isRunning: false,
                      status
                    },
                    toolID: id
                  })
                );
              } else if (json.event === 'error') {
                dispatchTokens(responseText);
                dispatchTokens.flush();
                dispatch(
                  ChatAIActions.setChatHistoryUpdateById({
                    entry: {
                      ...troubleshootErrorDeepThinking(responseText),
                      error: getFetchErrorMessage({ json: { detail: json.data } }),
                      isStreaming: false
                    },
                    id: chatEntryID
                  })
                );
              } else {
                console.warn(`Unrecognized event in response stream:`, JSON.stringify(json));
              }
            }
          }
        }
      };
      streamResponse()
        .catch(streamError => {
          if (session.aborted) {
            return;
          }
          if (streamError.name !== 'AbortError') {
            dispatch(
              ChatAIActions.setChatHistoryUpdateById({
                id: chatEntryID,
                entry: {
                  ...troubleshootErrorDeepThinking(responseText),
                  error: getFetchErrorMessage(streamError),
                  isStreaming: false,
                  isTruncated: false,
                  who: 'ai'
                }
              })
            );
          } else {
            // Stop button (or other abort): end Thinking loading with any partial tokens.
            dispatch(
              ChatAIActions.setChatHistoryUpdateById({
                id: chatEntryID,
                entry: {
                  ...troubleshootErrorDeepThinking(responseText, { includeThoughtTime: true }),
                  isCancelled: true,
                  isStreaming: false
                }
              })
            );
          }
          scrollIntoView();
        })
        .finally(() => {
          cancelStreamTokensRef.current = null;
          // Completed, failed, and user-aborted streams can all bill partial tokens.
          // Refresh AI Usage so aborted chats are included in request_count.
          if (!session.aborted) {
            dispatchAIResponseReceived();
          }
        });
      // Clear prompt input and return focus to it
      dispatch(ChatAIActions.setQuery(''));
      dispatch(ChatAIActions.setChatContext(''));
      textareaRef.current?.focus();
    },
    [
      alwaysNavigate,
      chatContext,
      conversationID,
      dispatch,
      interactionMode,
      pageContext,
      scrollIntoView,
      selectedModel,
      selectedProvider,
      wipeConversationForMode
    ]
  );

  const onSubmit = React.useCallback(() => {
    if (!query || query.trim().length === 0) {
      setValidated('error');
      return;
    }
    submitQuery(query);
  }, [query, submitQuery]);

  // The panel stays unmounted until it is visible, so a prompt requested elsewhere
  // (for example a troubleshooting suggestion) is handled once the chatbot opens.
  React.useEffect(() => {
    if (!pendingPrompt) {
      return;
    }
    const { forceSend, hideUser, interactionMode: requestedMode, intro, reuseEntryId, text } = pendingPrompt;
    dispatch(ChatAIActions.clearPendingPrompt());

    // Draft-only prompts: switch the mode selector and prefill the input, but keep the
    // current conversation until the user actually sends (or cancels by closing).
    if (reviewPromptBeforeSend && !forceSend && !intro) {
      if (requestedMode !== undefined && requestedMode !== interactionMode) {
        dispatch(ChatAIActions.setInteractionMode({ interactionMode: requestedMode }));
        if (chatHistory.size > 0 || conversationID !== '') {
          deferredConversationRestartRef.current = true;
        }
      }
      dispatch(ChatAIActions.setQuery(text));
      return;
    }

    const restarted = requestedMode !== undefined && restartConversationForMode(requestedMode);
    // Troubleshoot intros ask for confirmation before launching the investigation.
    if (intro) {
      dispatch(
        ChatAIActions.setChatHistoryAdd({
          entry: {
            actions: [],
            awaitingConfirm: true,
            confirmPrompt: text,
            id: uniqueId('ChatEntry_'),
            isCancelled: false,
            isStreaming: false,
            isTruncated: false,
            references: [],
            suppressCopy: true,
            text: intro,
            tools: ImmutableMap(),
            who: 'ai'
          }
        })
      );
      return;
    }
    submitQuery(text, {
      conversationId: restarted ? '' : undefined,
      hideUser: Boolean(hideUser),
      interactionMode: requestedMode,
      reuseEntryId
    });
  }, [
    chatHistory.size,
    conversationID,
    dispatch,
    interactionMode,
    pendingPrompt,
    restartConversationForMode,
    reviewPromptBeforeSend,
    submitQuery
  ]);

  const streamingResponseID: string | undefined = isStreaming ? (chatHistory.last()?.get('id') as string) : undefined;

  const onStreamCancel = React.useCallback(
    (e?: React.FormEvent) => {
      e?.preventDefault();
      if (streamingResponseID) {
        // Drop any trailing throttled token update that would re-set isLoading.
        cancelStreamTokensRef.current?.();
        streamController.abort();
        const entry = chatHistory.find(chatEntry => chatEntry.get('id') === streamingResponseID);
        // deepThinking may be an Immutable Map or a plain object after mergeIn updates.
        const hasDeepThinking = entry?.get('deepThinking') != null;
        const body = String(entry?.getIn(['deepThinking', 'body']) ?? '').trim();
        const startedAt = thinkStartedAtRef.current ?? Date.now();
        const thoughtSeconds = Math.max(1, Math.round((Date.now() - startedAt) / 1000));
        dispatch(
          ChatAIActions.setChatHistoryUpdateById({
            id: streamingResponseID,
            entry: {
              isCancelled: true,
              isStreaming: false,
              ...(hasDeepThinking
                ? body
                  ? {
                      deepThinking: {
                        body,
                        isLoading: false,
                        subheading: translate('Thought for {{seconds}} seconds', {
                          seconds: thoughtSeconds
                        }),
                        toggleContent: translate('Show thinking')
                      },
                      suppressCopy: false
                    }
                  : {
                      deepThinking: {
                        body: '',
                        isLoading: false,
                        subheading: '',
                        toggleContent: ''
                      }
                    }
                : {})
            }
          })
        );
      }
    },
    [chatHistory, dispatch, streamController, streamingResponseID]
  );

  const handleTroubleshootModeChange = React.useCallback(
    (_event: React.FormEvent<HTMLInputElement>, checked: boolean) => {
      restartConversationForMode(checked ? 'troubleshoot' : 'ask');
    },
    [restartConversationForMode]
  );

  const modePlaceholder = interactionMode === 'ask' ? t('Ask a question...') : t('Describe the issue...');

  return (
    <div>
      <div className="chatbot-message-bar-wrapper">
        <style>{`
          .chatbot-message-bar-wrapper .pf-chatbot__message-bar {
            align-items: center;
          }
          .chatbot-message-bar-wrapper .pf-chatbot__message-bar:not(.pf-m-multiline) .pf-chatbot__message-bar-input {
            align-items: center;
            display: flex;
          }
          /* Empty: optical center with send button. Typed: drop top margin so text is not bottom-shifted. */
          .chatbot-message-bar-wrapper .pf-chatbot__message-bar:not(.pf-m-multiline) .pf-chatbot__message-textarea:has(textarea:placeholder-shown) {
            margin-top: 1rem !important;
            margin-bottom: 0 !important;
          }
          .chatbot-message-bar-wrapper .pf-chatbot__message-bar:not(.pf-m-multiline) .pf-chatbot__message-textarea:has(textarea:not(:placeholder-shown)) {
            margin-block: 0 !important;
          }
          /* Dark theme: inset near-black input against the lighter floating chat surface. */
          :where(.pf-v6-theme-dark) .chatbot-message-bar-wrapper .pf-chatbot__message-bar {
            background-color: var(--pf-t--global--dark--background--color--100);
          }
        `}</style>
        <MessageBar
          alwayShowSendButton
          data-testid="chatbot-message-bar-input"
          handleStopButton={() => onStreamCancel()}
          hasAttachButton={false}
          hasStopButton={isStreaming}
          innerRef={textareaRef}
          isCompact
          isSendButtonDisabled={!query || query.trim().length === 0}
          onChange={e => onChange(e, e.target.value)}
          onSendMessage={onSubmit}
          placeholder={modePlaceholder}
          validated={validated}
          value={query}
        />
      </div>
      <div className={modeSwitchRowStyle}>
        <Switch
          data-test="chatbot-troubleshoot-mode"
          id="chatbot-troubleshoot-mode"
          isChecked={interactionMode === 'troubleshoot'}
          label={t('Troubleshoot mode')}
          onChange={handleTroubleshootModeChange}
        />
      </div>
      <ToolModal />
    </div>
  );
});
Prompt.displayName = 'Prompt';
