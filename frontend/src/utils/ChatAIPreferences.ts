import { KIALI_CHAT_ALWAYS_NAVIGATE, KIALI_CHAT_REVIEW_PROMPT_BEFORE_SEND } from 'types/Common';

const readBooleanPreference = (key: string, defaultValue: boolean): boolean => {
  const stored = localStorage.getItem(key);
  if (stored === null) {
    return defaultValue;
  }
  return stored === 'true';
};

/** Default on: chatbot may follow navigation actions without asking each time. */
export const readAlwaysNavigatePreference = (): boolean => readBooleanPreference(KIALI_CHAT_ALWAYS_NAVIGATE, true);

export const persistAlwaysNavigatePreference = (alwaysNavigate: boolean): void => {
  localStorage.setItem(KIALI_CHAT_ALWAYS_NAVIGATE, String(alwaysNavigate));
};

/** Default on: page-started and suggested prompts land in the input for review. */
export const readReviewPromptBeforeSendPreference = (): boolean =>
  readBooleanPreference(KIALI_CHAT_REVIEW_PROMPT_BEFORE_SEND, true);

export const persistReviewPromptBeforeSendPreference = (reviewPromptBeforeSend: boolean): void => {
  localStorage.setItem(KIALI_CHAT_REVIEW_PROMPT_BEFORE_SEND, String(reviewPromptBeforeSend));
};
