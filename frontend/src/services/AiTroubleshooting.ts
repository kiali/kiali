import type { Dispatch } from 'redux';

import { ChatAIActions } from 'actions/ChatAIActions';
import type { KialiAppAction } from 'actions/KialiAppAction';
import type { ApiError } from 'types/Api';
import type { TroubleshootingProblem } from 'types/Chatbot';
import * as API from 'services/Api';

// Bumped on logout/login so in-flight scans from a previous browser session cannot
// write into the next user's Redux state (token-auth keeps the SPA alive).
let troubleshootingScanSession = 0;

export const invalidateTroubleshootingScans = (): void => {
  troubleshootingScanSession += 1;
};

// Loads the mesh scan into Redux so pages other than the AI Dashboard can read it.
// isCurrent lets a caller drop the result when the user opened an analysis modal
// while the request was still in flight.
export const loadTroubleshootingScan = async (
  dispatch: Dispatch<KialiAppAction>,
  isCurrent: () => boolean = () => true
): Promise<void> => {
  const session = troubleshootingScanSession;
  try {
    const response = await API.getAITroubleshooting();
    if (!isCurrent() || session !== troubleshootingScanSession) {
      return;
    }
    const data = response.data as TroubleshootingProblem[] | { problems?: TroubleshootingProblem[] } | undefined;
    const problems = Array.isArray(data) ? data : (data?.problems ?? []);
    dispatch(ChatAIActions.setTroubleshootingProblems(problems));
  } catch (err) {
    if (!isCurrent() || session !== troubleshootingScanSession) {
      return;
    }
    dispatch(ChatAIActions.setTroubleshootingError(API.getErrorString(err as ApiError)));
  }
};
