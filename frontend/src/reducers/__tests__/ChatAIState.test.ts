import { List as ImmutableList, Map as ImmutableMap } from 'immutable';
import { ChatAIActions } from '../../actions/ChatAIActions';
import { LoginActions } from '../../actions/LoginActions';
import {
  AiTroubleshootingStateReducer,
  ChatAiStateReducer,
  INITIAL_CHAT_AI_STATE,
  INITIAL_TROUBLESHOOTING_STATE
} from '../ChatAIState';
import { emptyTroubleshootingHideRules, HIDDEN_PROBLEMS_RULES_KEY } from '../../utils/TroubleshootingStorage';

const makeAiEntry = (id: string, overrides: Record<string, unknown> = {}): ImmutableMap<string, unknown> =>
  ImmutableMap({
    id,
    who: 'ai',
    text: '',
    isStreaming: false,
    isCancelled: false,
    isTruncated: false,
    tools: ImmutableMap(),
    ...overrides
  });

describe('ChatAiStateReducer', () => {
  it.each([LoginActions.logoutSuccess(), LoginActions.sessionExpired()])(
    'clears the investigation on $type and preserves browser preferences',
    action => {
      const state = ChatAiStateReducer(
        {
          ...INITIAL_CHAT_AI_STATE,
          allowed: true,
          alwaysNavigate: false,
          chatContext: 'previous workload health',
          chatHistory: ImmutableList([makeAiEntry('investigation')]),
          conversationID: 'previous-conversation',
          enabled: true,
          interactionMode: 'troubleshoot',
          openTool: ImmutableMap({ chatEntryIndex: 0, id: 'tool-1' }),
          query: 'unfinished draft',
          resourceHealth: { namespace: 'bookinfo', resourceKind: 'workload', resourceName: 'reviews' },
          reviewPromptBeforeSend: false
        },
        ChatAIActions.setPendingPrompt('investigate reviews')
      );

      expect(ChatAiStateReducer(state, action)).toEqual({
        ...INITIAL_CHAT_AI_STATE,
        alwaysNavigate: false,
        reviewPromptBeforeSend: false
      });
    }
  );

  describe('setChatHistoryUpdateTool', () => {
    it('merges tool_result into an existing tool without discarding the tool name', () => {
      const entryId = 'entry-1';
      const toolId = 'tc-1';

      // Start: one AI entry with a running tool_call
      const stateWithToolCall = ChatAiStateReducer(
        { ...INITIAL_CHAT_AI_STATE, chatHistory: ImmutableList([makeAiEntry(entryId)]) },
        ChatAIActions.setChatHistoryUpdateTool({
          id: entryId,
          toolID: toolId,
          tool: { name: 'get_mesh_status', args: {}, isRunning: true }
        })
      );

      // Act: receive tool_result (isRunning → false, status set)
      const stateWithToolResult = ChatAiStateReducer(
        stateWithToolCall,
        ChatAIActions.setChatHistoryUpdateTool({
          id: entryId,
          toolID: toolId,
          tool: { content: '{"status":"Healthy"}', isRunning: false, status: 'success' }
        })
      );

      const tool = (stateWithToolResult.chatHistory.getIn([0, 'tools']) as ImmutableMap<string, unknown>).get(
        toolId
      ) as ImmutableMap<string, unknown>;

      expect(tool.get('name')).toBe('get_mesh_status');
      expect(tool.get('isRunning')).toBe(false);
      expect(tool.get('status')).toBe('success');
      expect(tool.get('content')).toBe('{"status":"Healthy"}');
    });
  });

  describe('setChatHistoryUpdateById', () => {
    it('does not mutate history when the target id does not exist', () => {
      const stateWithEntry = ChatAiStateReducer(
        INITIAL_CHAT_AI_STATE,
        ChatAIActions.setChatHistoryAdd({
          entry: {
            id: 'real-entry',
            who: 'ai',
            text: 'hello',
            isStreaming: false,
            isCancelled: false,
            isTruncated: false
          }
        })
      );

      const stateAfter = ChatAiStateReducer(
        stateWithEntry,
        ChatAIActions.setChatHistoryUpdateById({
          id: 'nonexistent-id',
          entry: { text: 'should not appear' }
        })
      );

      // The chatHistory reference must be identical — no mutation
      expect(stateAfter.chatHistory).toBe(stateWithEntry.chatHistory);
    });
  });

  describe('pendingPrompt', () => {
    it('stores a prompt to send and clears it after the chatbot consumes it', () => {
      const requested = ChatAiStateReducer(
        INITIAL_CHAT_AI_STATE,
        ChatAIActions.setPendingPrompt('Why is this failing?')
      );
      expect(requested.pendingPrompt).toEqual({ nonce: 1, text: 'Why is this failing?' });

      const again = ChatAiStateReducer(requested, ChatAIActions.setPendingPrompt('Why is this failing?'));
      expect(again.pendingPrompt?.nonce).toBe(2);

      const cleared = ChatAiStateReducer(again, ChatAIActions.clearPendingPrompt());
      expect(cleared.pendingPrompt).toBeUndefined();
    });
  });
});

describe('AiTroubleshootingStateReducer', () => {
  const aiConfig = {
    chat: {
      allowed: true,
      defaultProvider: '',
      enabled: true,
      providers: [],
      store: { enabled: false }
    },
    consumption: { allowed: false, enabled: false },
    enabled: true
  };

  it('stores hide rules for problem, rule, cluster, namespace, and resource type and keeps them across AI config refreshes', () => {
    let state = AiTroubleshootingStateReducer(
      { ...INITIAL_TROUBLESHOOTING_STATE, hideRules: emptyTroubleshootingHideRules() },
      ChatAIActions.hideTroubleshootingProblem('prob-1')
    );
    expect(state.hideRules.problemIds).toEqual(['prob-1']);
    expect(AiTroubleshootingStateReducer(state, ChatAIActions.hideTroubleshootingProblem('prob-1'))).toBe(state);

    state = AiTroubleshootingStateReducer(state, ChatAIActions.hideTroubleshootingRule('dp-resource-unhealthy'));
    state = AiTroubleshootingStateReducer(state, ChatAIActions.hideTroubleshootingCluster('east'));
    state = AiTroubleshootingStateReducer(state, ChatAIActions.hideTroubleshootingNamespace('bookinfo'));
    state = AiTroubleshootingStateReducer(state, ChatAIActions.hideTroubleshootingResourceType('service'));
    expect(state.hideRules).toEqual({
      clusters: ['east'],
      namespaces: ['bookinfo'],
      problemIds: ['prob-1'],
      resourceTypes: ['service'],
      ruleIds: ['dp-resource-unhealthy']
    });
    expect(sessionStorage.getItem(HIDDEN_PROBLEMS_RULES_KEY)).toBe(JSON.stringify(state.hideRules));

    const refreshed = AiTroubleshootingStateReducer(state, ChatAIActions.setAI(aiConfig));
    expect(refreshed.hideRules).toEqual(state.hideRules);

    const shown = AiTroubleshootingStateReducer(
      AiTroubleshootingStateReducer(
        AiTroubleshootingStateReducer(refreshed, ChatAIActions.showTroubleshootingCluster('east')),
        ChatAIActions.showTroubleshootingNamespace('bookinfo')
      ),
      ChatAIActions.showTroubleshootingResourceType('service')
    );
    expect(shown.hideRules).toEqual({
      clusters: [],
      namespaces: [],
      problemIds: ['prob-1'],
      resourceTypes: [],
      ruleIds: ['dp-resource-unhealthy']
    });
    expect(sessionStorage.getItem(HIDDEN_PROBLEMS_RULES_KEY)).toBe(JSON.stringify(shown.hideRules));

    const cleared = AiTroubleshootingStateReducer(shown, ChatAIActions.clearTroubleshootingHideRules());
    expect(cleared.hideRules).toEqual(emptyTroubleshootingHideRules());
    expect(sessionStorage.getItem(HIDDEN_PROBLEMS_RULES_KEY)).toBe(JSON.stringify(emptyTroubleshootingHideRules()));
  });

  it('stores the troubleshooting scan and keeps it when AI config is refreshed', () => {
    const problems = [
      {
        category: 'data_plane',
        id: 'dp-1',
        impact: 'Reviews is unhealthy',
        namespace: 'bookinfo',
        problem: 'health is DEGRADED',
        ruleId: 'dp-resource-unhealthy',
        target: 'Workload: bookinfo/reviews',
        title: 'Workload "reviews" is DEGRADED'
      }
    ];
    const stored = AiTroubleshootingStateReducer(
      INITIAL_TROUBLESHOOTING_STATE,
      ChatAIActions.setTroubleshootingProblems(problems)
    );
    expect(stored.loaded).toBe(true);
    expect(stored.error).toBe('');
    expect(stored.problems).toEqual(problems);

    const failed = AiTroubleshootingStateReducer(stored, ChatAIActions.setTroubleshootingError('unavailable'));
    expect(failed.loaded).toBe(true);
    expect(failed.error).toBe('unavailable');
    expect(failed.problems).toEqual(problems);

    const refreshed = AiTroubleshootingStateReducer(failed, ChatAIActions.setAI(aiConfig));
    expect(refreshed.problems).toEqual(problems);
  });

  it('clears stale scan results on loginRequest while preserving hide rules across page reloads', () => {
    const savedRules = {
      clusters: ['east'],
      namespaces: ['bookinfo'],
      problemIds: ['prob-1'],
      resourceTypes: ['service'],
      ruleIds: ['dp-resource-unhealthy']
    };
    sessionStorage.setItem(HIDDEN_PROBLEMS_RULES_KEY, JSON.stringify(savedRules));

    const stored = AiTroubleshootingStateReducer(
      {
        error: 'previous',
        hideRules: savedRules,
        loaded: true,
        problems: [
          {
            category: 'data_plane',
            id: 'dp-1',
            impact: 'Reviews is unhealthy',
            namespace: 'bookinfo',
            problem: 'health is DEGRADED',
            ruleId: 'dp-resource-unhealthy',
            target: 'Workload: bookinfo/reviews',
            title: 'Workload "reviews" is DEGRADED'
          }
        ]
      },
      LoginActions.loginRequest()
    );

    expect(stored).toEqual({
      error: '',
      hideRules: savedRules,
      loaded: false,
      problems: []
    });
    expect(sessionStorage.getItem(HIDDEN_PROBLEMS_RULES_KEY)).toBe(JSON.stringify(savedRules));
  });

  it.each([
    ['logoutSuccess', LoginActions.logoutSuccess()],
    ['sessionExpired', LoginActions.sessionExpired()]
  ])('clears scan results and hide rules on %s', (_name, action) => {
    sessionStorage.setItem(
      HIDDEN_PROBLEMS_RULES_KEY,
      JSON.stringify({
        clusters: ['east'],
        namespaces: ['bookinfo'],
        problemIds: ['prob-1'],
        resourceTypes: ['service'],
        ruleIds: ['dp-resource-unhealthy']
      })
    );
    const stored = AiTroubleshootingStateReducer(
      {
        error: 'previous',
        hideRules: {
          clusters: ['east'],
          namespaces: ['bookinfo'],
          problemIds: ['prob-1'],
          resourceTypes: ['service'],
          ruleIds: ['dp-resource-unhealthy']
        },
        loaded: true,
        problems: [
          {
            category: 'data_plane',
            id: 'dp-1',
            impact: 'Reviews is unhealthy',
            namespace: 'bookinfo',
            problem: 'health is DEGRADED',
            ruleId: 'dp-resource-unhealthy',
            target: 'Workload: bookinfo/reviews',
            title: 'Workload "reviews" is DEGRADED'
          }
        ]
      },
      action
    );

    expect(stored).toEqual({
      error: '',
      hideRules: emptyTroubleshootingHideRules(),
      loaded: false,
      problems: []
    });
    expect(sessionStorage.getItem(HIDDEN_PROBLEMS_RULES_KEY)).toBe(JSON.stringify(emptyTroubleshootingHideRules()));
  });
});
