// Action Creators allow us to create typesafe utilities for dispatching actions
import type { ActionType } from 'types/typesafeActionsLegacy';
import { createStandardAction } from 'types/typesafeActionsLegacy';
import { ActionKeys } from './ActionKeys';
import type {
  AIConfig,
  ChatAIConfig,
  ChatEntry,
  ChatInteractionMode,
  ChatResourceHealth,
  PendingChatPrompt,
  Tool,
  TroubleshootingProblem
} from 'types/Chatbot';

export const setAI = createStandardAction(ActionKeys.CHAT_AI_SET_AI)<AIConfig>();
export const setAIChat = createStandardAction(ActionKeys.CHAT_AI_SET_AI_CHAT)<ChatAIConfig>();
export const setConversationID = createStandardAction(ActionKeys.CHAT_AI_SET_CONVERSATION_ID)<{
  id: string | undefined;
}>();
export const setSelectedProvider = createStandardAction(ActionKeys.CHAT_AI_SET_SELECTED_PROVIDER)<{
  provider: string;
}>();
export const setSelectedModel = createStandardAction(ActionKeys.CHAT_AI_SET_SELECTED_MODEL)<{ model: string }>();
export const setChatHistoryClear = createStandardAction(ActionKeys.CHAT_AI_SET_CHAT_HISTORY_CLEAR)();
export const setChatHistoryAdd = createStandardAction(ActionKeys.CHAT_AI_SET_CHAT_HISTORY_ADD)<{ entry: ChatEntry }>();
export const setChatHistoryUpdateById = createStandardAction(ActionKeys.CHAT_AI_SET_CHAT_HISTORY_UPDATE_BY_ID)<{
  entry: Partial<ChatEntry>;
  id: string;
}>();
export const setChatHistoryUpdateTool = createStandardAction(ActionKeys.CHAT_AI_SET_CHAT_HISTORY_UPDATE_TOOL)<{
  id: string;
  tool: Partial<Tool>;
  toolID: string;
}>();
export const setQuery = createStandardAction(ActionKeys.CHAT_AI_SET_QUERY)<string>();
export const setChatContext = createStandardAction(ActionKeys.CHAT_AI_SET_CONTEXT)<string>();
export const setPendingPrompt = createStandardAction(ActionKeys.CHAT_AI_SET_PENDING_PROMPT)<
  PendingChatPrompt | string
>();
export const setChatVisible = createStandardAction(ActionKeys.CHAT_AI_SET_VISIBLE)<boolean>();
export const clearPendingPrompt = createStandardAction(ActionKeys.CHAT_AI_CLEAR_PENDING_PROMPT)();
export const setOpenTool = createStandardAction(ActionKeys.CHAT_AI_SET_OPEN_TOOL)<{
  chatEntryIndex: number;
  id: string;
}>();
export const clearOpenTool = createStandardAction(ActionKeys.CHAT_AI_CLEAR_OPEN_TOOL)();
export const setAlwaysNavigate = createStandardAction(ActionKeys.CHAT_AI_SET_ALWAYS_NAVIGATE)<{
  alwaysNavigate: boolean;
}>();
export const setReviewPromptBeforeSend = createStandardAction(ActionKeys.CHAT_AI_SET_REVIEW_PROMPT_BEFORE_SEND)<{
  reviewPromptBeforeSend: boolean;
}>();
export const setInteractionMode = createStandardAction(ActionKeys.CHAT_AI_SET_INTERACTION_MODE)<{
  interactionMode: ChatInteractionMode;
}>();
export const setResourceHealth = createStandardAction(ActionKeys.CHAT_AI_SET_RESOURCE_HEALTH)<ChatResourceHealth>();
export const clearResourceHealth = createStandardAction(ActionKeys.CHAT_AI_CLEAR_RESOURCE_HEALTH)();
export const clearTroubleshootingHideRules = createStandardAction(
  ActionKeys.CHAT_AI_CLEAR_TROUBLESHOOTING_HIDE_RULES
)();
export const hideTroubleshootingCluster = createStandardAction(
  ActionKeys.CHAT_AI_HIDE_TROUBLESHOOTING_CLUSTER
)<string>();
export const hideTroubleshootingNamespace = createStandardAction(
  ActionKeys.CHAT_AI_HIDE_TROUBLESHOOTING_NAMESPACE
)<string>();
export const hideTroubleshootingProblem = createStandardAction(
  ActionKeys.CHAT_AI_HIDE_TROUBLESHOOTING_PROBLEM
)<string>();
export const hideTroubleshootingResourceType = createStandardAction(
  ActionKeys.CHAT_AI_HIDE_TROUBLESHOOTING_RESOURCE_TYPE
)<string>();
export const hideTroubleshootingRule = createStandardAction(ActionKeys.CHAT_AI_HIDE_TROUBLESHOOTING_RULE)<string>();
export const setTroubleshootingError = createStandardAction(ActionKeys.CHAT_AI_SET_TROUBLESHOOTING_ERROR)<string>();
export const setTroubleshootingProblems = createStandardAction(ActionKeys.CHAT_AI_SET_TROUBLESHOOTING_PROBLEMS)<
  TroubleshootingProblem[]
>();
export const showTroubleshootingCluster = createStandardAction(
  ActionKeys.CHAT_AI_SHOW_TROUBLESHOOTING_CLUSTER
)<string>();
export const showTroubleshootingNamespace = createStandardAction(
  ActionKeys.CHAT_AI_SHOW_TROUBLESHOOTING_NAMESPACE
)<string>();
export const showTroubleshootingProblem = createStandardAction(ActionKeys.CHAT_AI_SHOW_TROUBLESHOOTING_PROBLEM)<
  string | string[]
>();
export const showTroubleshootingResourceType = createStandardAction(
  ActionKeys.CHAT_AI_SHOW_TROUBLESHOOTING_RESOURCE_TYPE
)<string>();
export const showTroubleshootingRule = createStandardAction(ActionKeys.CHAT_AI_SHOW_TROUBLESHOOTING_RULE)<string>();

export const ChatAIActions = {
  setAI,
  setAIChat,
  setAlwaysNavigate,
  setReviewPromptBeforeSend,
  setInteractionMode,
  setChatContext,
  setQuery,
  setPendingPrompt,
  setChatVisible,
  clearPendingPrompt,
  setChatHistoryClear,
  setChatHistoryAdd,
  setChatHistoryUpdateById,
  setChatHistoryUpdateTool,
  setConversationID,
  setSelectedProvider,
  setSelectedModel,
  setOpenTool,
  clearOpenTool,
  setResourceHealth,
  clearResourceHealth,
  clearTroubleshootingHideRules,
  hideTroubleshootingCluster,
  hideTroubleshootingNamespace,
  hideTroubleshootingProblem,
  hideTroubleshootingResourceType,
  hideTroubleshootingRule,
  setTroubleshootingError,
  setTroubleshootingProblems,
  showTroubleshootingCluster,
  showTroubleshootingNamespace,
  showTroubleshootingProblem,
  showTroubleshootingResourceType,
  showTroubleshootingRule
};

export type ChatAIAction = ActionType<typeof ChatAIActions>;
