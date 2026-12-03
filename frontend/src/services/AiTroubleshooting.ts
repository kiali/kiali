import type { Dispatch } from 'redux';

import { ChatAIActions } from 'actions/ChatAIActions';
import type { KialiAppAction } from 'actions/KialiAppAction';
import { serverConfig } from 'config/ServerConfig';
import type { ApiError } from 'types/Api';
import type { TroubleshootingProblem } from 'types/Chatbot';
import * as API from 'services/Api';

// Bumped on logout/login so in-flight scans from a previous browser session cannot
// write into the next user's Redux state (token-auth keeps the SPA alive).
let troubleshootingScanSession = 0;
let inFlightScan: { checks: Array<() => boolean>; promise: Promise<void>; session: number } | undefined;

export const invalidateTroubleshootingScans = (): void => {
  troubleshootingScanSession += 1;
  inFlightScan = undefined;
};

// Loads the mesh scan into Redux so pages other than the AI Dashboard can read it.
// isCurrent lets a caller drop the result when it unmounts before completion
// (unless another mounted caller joined the same in-flight scan).
export const loadTroubleshootingScan = (
  dispatch: Dispatch<KialiAppAction>,
  isCurrent: () => boolean = () => true
): Promise<void> => {
  if (serverConfig.troubleshootingEnabled === false) {
    return Promise.resolve();
  }

  const session = troubleshootingScanSession;
  if (inFlightScan && inFlightScan.session === session) {
    inFlightScan.checks.push(isCurrent);
    return inFlightScan.promise;
  }

  const checks: Array<() => boolean> = [isCurrent];
  const scanEntry: { checks: Array<() => boolean>; promise: Promise<void>; session: number } = {
    checks,
    promise: Promise.resolve(),
    session
  };

  scanEntry.promise = (async (): Promise<void> => {
    try {
      const response = await API.getAITroubleshooting();
      if (session !== troubleshootingScanSession || !checks.some(fn => fn())) {
        return;
      }
      const data = response.data as TroubleshootingProblem[] | { problems?: TroubleshootingProblem[] } | undefined;
      const problems = Array.isArray(data) ? data : (data?.problems ?? []);
      dispatch(ChatAIActions.setTroubleshootingProblems(problems));
    } catch (err) {
      if (session !== troubleshootingScanSession || !checks.some(fn => fn())) {
        return;
      }
      dispatch(ChatAIActions.setTroubleshootingError(API.getErrorString(err as ApiError)));
    } finally {
      if (inFlightScan === scanEntry) {
        inFlightScan = undefined;
      }
    }
  })();

  inFlightScan = scanEntry;
  return scanEntry.promise;
};
