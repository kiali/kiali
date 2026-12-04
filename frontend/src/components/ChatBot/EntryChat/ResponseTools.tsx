import type { Map as ImmutableMap } from 'immutable';
import * as React from 'react';
import { useDispatch, useSelector } from 'react-redux';
import { MarkdownContent, ToolCall, ToolResponse } from '@patternfly/chatbot';
import { Button, ButtonVariant } from '@patternfly/react-core';
import type { KialiAppState } from 'store/Store';
import type { Tool } from 'types/Chatbot';
import { ChatAIActions } from 'actions/ChatAIActions';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import { t } from 'utils/I18nUtils';
import {
  buildToolResponseMarkdown,
  isToolResponseContentTruncated,
  toolStatusSubheading
} from './toolResponseMarkdown';

type ToolProps = {
  entryIndex: number;
  toolID: string;
};

const toolsStackStyle = kialiStyle({
  display: 'flex',
  flexDirection: 'column',
  gap: PFSpacer.sm,
  marginTop: PFSpacer.sm,
  width: '100%'
});

const viewFullResponseStyle = kialiStyle({
  marginTop: PFSpacer.sm
});

const ToolResponseCard: React.FC<ToolProps> = ({ entryIndex, toolID }) => {
  const dispatch = useDispatch();
  const toolMap = useSelector((s: KialiAppState) => s.ai.chat.chatHistory.getIn([entryIndex, 'tools', toolID])) as any;
  const tool: Tool | undefined = React.useMemo(() => toolMap?.toJS() as Tool, [toolMap]);

  const onViewFullResponse = React.useCallback(() => {
    dispatch(ChatAIActions.setOpenTool({ chatEntryIndex: entryIndex, id: toolID }));
  }, [dispatch, entryIndex, toolID]);

  if (!tool) {
    return null;
  }

  if (tool.isRunning) {
    return (
      <div data-test={`ai-tool-response-${tool.name}`}>
        <ToolCall
          isLoading
          loadingText={t('Running {{name}}…', { name: tool.name })}
          shouldRetainStyles
          titleText={t("Calling '{{name}}'", { name: tool.name })}
        />
      </div>
    );
  }

  const markdown = buildToolResponseMarkdown(tool, true);
  const showViewFullResponse = !tool.isDenied && isToolResponseContentTruncated(tool);

  return (
    <div data-test={`ai-tool-response-${tool.name}`}>
      <ToolResponse
        body={
          markdown || showViewFullResponse ? (
            <>
              {markdown ? <MarkdownContent content={markdown} shouldRetainStyles /> : null}
              {showViewFullResponse && (
                <div className={viewFullResponseStyle}>
                  <Button
                    data-test={`ai-tool-view-full-response-${tool.name}`}
                    isInline
                    onClick={onViewFullResponse}
                    variant={ButtonVariant.link}
                  >
                    {t('View full response')}
                  </Button>
                </div>
              )}
            </>
          ) : undefined
        }
        isDefaultExpanded={false}
        isSubheadingMarkdown
        isToggleContentMarkdown
        shouldRetainStyles
        subheading={toolStatusSubheading(tool)}
        toggleContent={`**${t('Tool response')}:** ${tool.name}`}
      />
    </div>
  );
};

type ResponseToolsProps = {
  entryIndex: number;
};

const ResponseTools: React.FC<ResponseToolsProps> = ({ entryIndex }) => {
  const tools: ImmutableMap<string, ImmutableMap<string, unknown>> = useSelector((s: KialiAppState) =>
    s.ai.chat.chatHistory.getIn([entryIndex, 'tools'])
  ) as ImmutableMap<string, ImmutableMap<string, unknown>>;

  const completedTools = tools.filter(
    tool => !tool.get('isUserApproval') || !!tool.get('isApproved') || !!tool.get('isDenied')
  );

  if (completedTools.size === 0) {
    return null;
  }

  return (
    <div className={toolsStackStyle} data-test="ai-tool-responses">
      {completedTools
        .keySeq()
        .toArray()
        .map(toolID => (
          <ToolResponseCard entryIndex={entryIndex} key={toolID} toolID={toolID} />
        ))}
    </div>
  );
};

export { ResponseTools };
