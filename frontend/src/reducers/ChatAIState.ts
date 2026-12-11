import { combineReducers } from 'redux';
import type { AIRightView, ChatAIState, TroubleshootingAIState } from '../store/Store';
import { updateState } from '../utils/Reducer';
import type { KialiAppAction } from '../actions/KialiAppAction';
import { getType } from 'types/typesafeActionsLegacy';
import { ChatAIActions } from 'actions/ChatAIActions';
import { LoginActions } from 'actions/LoginActions';
import { List as ImmutableList, Map as ImmutableMap } from 'immutable';
import type { ChatAIConfig, TroubleshootingHideRules } from 'types/Chatbot';
import { invalidateTroubleshootingScans } from 'services/AiTroubleshooting';
import { readAlwaysNavigatePreference, readReviewPromptBeforeSendPreference } from 'utils/ChatAIPreferences';
import {
  emptyTroubleshootingHideRules,
  readTroubleshootingHideRules,
  writeTroubleshootingHideRules
} from 'utils/TroubleshootingStorage';

export const INITIAL_AI_RIGHT_VIEW_STATE: AIRightView = {
  allowed: false,
  enabled: false
};

export const clearedTroubleshootingState = (): TroubleshootingAIState => ({
  error: '',
  hideRules: emptyTroubleshootingHideRules(),
  loaded: false,
  problems: []
});

export const INITIAL_TROUBLESHOOTING_STATE: TroubleshootingAIState = {
  ...clearedTroubleshootingState(),
  // Restore hide rules after a full page reload in the same browser tab.
  hideRules: readTroubleshootingHideRules()
};

export const INITIAL_CHAT_AI_STATE: ChatAIState = {
  allowed: false,
  alwaysNavigate: readAlwaysNavigatePreference(),
  chatContext: '',
  chatHistory: ImmutableList(),
  conversationID: '',
  defaultProvider: '',
  enabled: false,
  interactionMode: 'ask',
  openTool: ImmutableMap({ chatEntryIndex: null, id: null }),
  providers: [],
  query: '',
  reviewPromptBeforeSend: readReviewPromptBeforeSendPreference(),
  resourceHealth: undefined,
  selectedModel: '',
  selectedProvider: '',
  visible: false
};

function applyAIChatConfig(state: ChatAIState, chat: ChatAIConfig): ChatAIState {
  const providers = chat.providers ?? [];
  const defaultProvider = providers.find(provider => provider.name === chat.defaultProvider);
  return updateState(state, {
    allowed: chat.allowed,
    enabled: chat.enabled,
    providers,
    defaultProvider: chat.defaultProvider,
    selectedProvider: chat.defaultProvider,
    selectedModel: defaultProvider?.defaultModel || defaultProvider?.models[0]?.name
  });
}

// This Reducer manages the 'ai.chat' portion of Redux Store
export const ChatAiStateReducer = (state: ChatAIState = INITIAL_CHAT_AI_STATE, action: KialiAppAction): ChatAIState => {
  switch (action.type) {
    case getType(LoginActions.logoutSuccess):
    case getType(LoginActions.sessionExpired):
      return {
        ...INITIAL_CHAT_AI_STATE,
        alwaysNavigate: state.alwaysNavigate,
        reviewPromptBeforeSend: state.reviewPromptBeforeSend
      };
    case getType(ChatAIActions.setAI):
      return applyAIChatConfig(state, action.payload.chat);
    case getType(ChatAIActions.setAIChat):
      return applyAIChatConfig(state, action.payload);
    case getType(ChatAIActions.setConversationID): {
      return updateState(state, { conversationID: action.payload.id ?? '' });
    }
    case getType(ChatAIActions.setSelectedProvider): {
      return updateState(state, { selectedProvider: action.payload.provider });
    }
    case getType(ChatAIActions.setSelectedModel): {
      return updateState(state, { selectedModel: action.payload.model });
    }
    case getType(ChatAIActions.setChatHistoryClear): {
      return updateState(state, { chatHistory: ImmutableList(), chatContext: '' });
    }
    case getType(ChatAIActions.setChatContext): {
      return updateState(state, { chatContext: action.payload });
    }
    case getType(ChatAIActions.setChatHistoryAdd): {
      const history = state.chatHistory.push(ImmutableMap(action.payload.entry));
      return updateState(state, { chatHistory: history });
    }
    case getType(ChatAIActions.setQuery): {
      return updateState(state, { query: action.payload });
    }
    case getType(ChatAIActions.setPendingPrompt): {
      const request = typeof action.payload === 'string' ? { text: action.payload } : action.payload;
      return updateState(state, {
        pendingPrompt: {
          ...(request.forceSend ? { forceSend: true } : {}),
          ...(request.hideUser ? { hideUser: true } : {}),
          ...(request.interactionMode ? { interactionMode: request.interactionMode } : {}),
          ...(request.intro ? { intro: request.intro } : {}),
          ...(request.reuseEntryId ? { reuseEntryId: request.reuseEntryId } : {}),
          nonce: (state.pendingPrompt?.nonce ?? 0) + 1,
          text: request.text
        },
        visible: true
      });
    }
    case getType(ChatAIActions.setChatVisible): {
      return updateState(state, { visible: action.payload });
    }
    case getType(ChatAIActions.clearPendingPrompt): {
      return updateState(state, { pendingPrompt: undefined });
    }
    case getType(ChatAIActions.setChatHistoryUpdateById): {
      const index = state.chatHistory.findIndex((entry: any) => entry.get('id') === action.payload.id);
      const history = index > -1 ? state.chatHistory.mergeIn([index], action.payload.entry) : state.chatHistory;
      return updateState(state, { chatHistory: history });
    }
    case getType(ChatAIActions.setChatHistoryUpdateTool): {
      const index = state.chatHistory.findIndex((entry: any) => entry.get('id') === action.payload.id);
      const history =
        index > -1
          ? state.chatHistory.mergeIn([index, 'tools', action.payload.toolID], action.payload.tool)
          : state.chatHistory;
      return updateState(state, { chatHistory: history });
    }
    case getType(ChatAIActions.setOpenTool): {
      return updateState(state, {
        openTool: state.openTool.set('chatEntryIndex', action.payload.chatEntryIndex).set('id', action.payload.id)
      });
    }
    case getType(ChatAIActions.clearOpenTool): {
      return updateState(state, {
        openTool: state.openTool.set('chatEntryIndex', null).set('id', null)
      });
    }
    case getType(ChatAIActions.setAlwaysNavigate): {
      return updateState(state, { alwaysNavigate: action.payload.alwaysNavigate });
    }
    case getType(ChatAIActions.setReviewPromptBeforeSend): {
      return updateState(state, { reviewPromptBeforeSend: action.payload.reviewPromptBeforeSend });
    }
    case getType(ChatAIActions.setInteractionMode): {
      return updateState(state, { interactionMode: action.payload.interactionMode });
    }
    case getType(ChatAIActions.setResourceHealth): {
      return updateState(state, { resourceHealth: action.payload });
    }
    case getType(ChatAIActions.clearResourceHealth): {
      return updateState(state, { resourceHealth: undefined });
    }
    default:
      return state;
  }
};

export const AiConsumptionStateReducer = (
  state: AIRightView = INITIAL_AI_RIGHT_VIEW_STATE,
  action: KialiAppAction
): AIRightView => {
  switch (action.type) {
    case getType(ChatAIActions.setAI): {
      const consumption = action.payload.consumption ?? INITIAL_AI_RIGHT_VIEW_STATE;
      return updateState(state, {
        allowed: consumption.allowed,
        enabled: consumption.enabled
      });
    }
    default:
      return state;
  }
};

const updateHideRuleList = (
  hideRules: TroubleshootingHideRules,
  key: keyof TroubleshootingHideRules,
  value: string,
  add: boolean
): TroubleshootingHideRules | undefined => {
  const trimmed = value.trim();
  if (!trimmed) {
    return undefined;
  }
  const current = hideRules[key] ?? [];
  if (add) {
    if (current.includes(trimmed)) {
      return undefined;
    }
    return { ...hideRules, [key]: [...current, trimmed] };
  }
  if (!current.includes(trimmed)) {
    return undefined;
  }
  return { ...hideRules, [key]: current.filter(item => item !== trimmed) };
};

export const AiTroubleshootingStateReducer = (
  state: TroubleshootingAIState = INITIAL_TROUBLESHOOTING_STATE,
  action: KialiAppAction
): TroubleshootingAIState => {
  const hideRules = state.hideRules ?? emptyTroubleshootingHideRules();

  switch (action.type) {
    case getType(ChatAIActions.setTroubleshootingProblems):
      return updateState(state, { error: '', loaded: true, problems: action.payload ?? [] });
    case getType(ChatAIActions.setTroubleshootingError):
      return updateState(state, { error: action.payload, loaded: true });
    case getType(ChatAIActions.hideTroubleshootingProblem): {
      const next = updateHideRuleList(hideRules, 'problemIds', action.payload, true);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.showTroubleshootingProblem): {
      const ids = Array.isArray(action.payload) ? action.payload : [action.payload];
      const unhiddenIds = new Set(ids.map(id => id.trim()).filter(Boolean));
      const current = hideRules.problemIds ?? [];
      const problemIds = current.filter(id => !unhiddenIds.has(id));
      if (problemIds.length === current.length) {
        return state;
      }
      const next = { ...hideRules, problemIds };
      writeTroubleshootingHideRules(next);
      return updateState(state, { hideRules: next });
    }
    case getType(ChatAIActions.hideTroubleshootingRule): {
      const next = updateHideRuleList(hideRules, 'ruleIds', action.payload, true);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.showTroubleshootingRule): {
      const next = updateHideRuleList(hideRules, 'ruleIds', action.payload, false);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.hideTroubleshootingCluster): {
      const next = updateHideRuleList(hideRules, 'clusters', action.payload, true);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.showTroubleshootingCluster): {
      const next = updateHideRuleList(hideRules, 'clusters', action.payload, false);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.hideTroubleshootingNamespace): {
      const next = updateHideRuleList(hideRules, 'namespaces', action.payload, true);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.showTroubleshootingNamespace): {
      const next = updateHideRuleList(hideRules, 'namespaces', action.payload, false);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.hideTroubleshootingResourceType): {
      const next = updateHideRuleList(hideRules, 'resourceTypes', action.payload, true);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.showTroubleshootingResourceType): {
      const next = updateHideRuleList(hideRules, 'resourceTypes', action.payload, false);
      if (next) {
        writeTroubleshootingHideRules(next);
        return updateState(state, { hideRules: next });
      }
      return state;
    }
    case getType(ChatAIActions.clearTroubleshootingHideRules): {
      const hasAny =
        hideRules.clusters.length > 0 ||
        hideRules.namespaces.length > 0 ||
        hideRules.problemIds.length > 0 ||
        hideRules.resourceTypes.length > 0 ||
        hideRules.ruleIds.length > 0;
      if (hasAny) {
        const cleared = emptyTroubleshootingHideRules();
        writeTroubleshootingHideRules(cleared);
        return updateState(state, { hideRules: cleared });
      }
      return state;
    }
    // Check-credentials on page reload (anonymous/header auth) also dispatches loginRequest;
    // drop any stale scan while keeping session hide rules intact until explicit logout/expiry.
    case getType(LoginActions.loginRequest): {
      invalidateTroubleshootingScans();
      return updateState(state, { error: '', loaded: false, problems: [] });
    }
    // Token-auth logout keeps the SPA alive; drop the previous user's scan and hide rules
    // so the next login never sees stale results or hidden state.
    case getType(LoginActions.logoutSuccess):
    case getType(LoginActions.sessionExpired): {
      invalidateTroubleshootingScans();
      writeTroubleshootingHideRules(emptyTroubleshootingHideRules());
      return clearedTroubleshootingState();
    }
    default:
      return state;
  }
};

const INITIAL_AI_ENABLED_STATE = false;

// Top-level AI master switch. Independent from chat.enabled / consumption.enabled.
const AiEnabledReducer = (state: boolean = INITIAL_AI_ENABLED_STATE, action: KialiAppAction): boolean => {
  switch (action.type) {
    case getType(ChatAIActions.setAI):
      return action.payload.enabled;
    default:
      return state;
  }
};

// This Reducer allows changes to the 'ai' portion of Redux Store
export const AiStateReducer = combineReducers({
  chat: ChatAiStateReducer,
  consumption: AiConsumptionStateReducer,
  enabled: AiEnabledReducer,
  troubleshooting: AiTroubleshootingStateReducer
});
