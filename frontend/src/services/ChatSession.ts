import { isAction, type Middleware } from 'redux';
import { ActionKeys } from 'actions/ActionKeys';

// Chat requests can outlive the drawer, including when it is minimized.
let chatSession = new AbortController();

export const getChatSessionSignal = (): AbortSignal => chatSession.signal;

export const chatSessionMiddleware: Middleware = () => next => action => {
  if (isAction(action) && (action.type === ActionKeys.LOGOUT_SUCCESS || action.type === ActionKeys.SESSION_EXPIRED)) {
    chatSession.abort();
    chatSession = new AbortController();
  }
  return next(action);
};
