import type { GlobalState } from '../store/Store';
import { updateState } from '../utils/Reducer';
import { GlobalActions } from '../actions/GlobalActions';
import type { KialiAppAction } from '../actions/KialiAppAction';
import { getType } from 'types/typesafeActionsLegacy';

export const INITIAL_GLOBAL_STATE: GlobalState = {
  colorScheme: '',
  contrastMode: '',
  isPageVisible: true,
  kiosk: '',
  kioskData: undefined,
  language: '',
  loadingCounter: 0,
  preferencesOpen: false,
  preferencesSection: undefined,
  systemAppearanceRevision: 0,
  theme: ''
};

// This Reducer allows changes to the 'globalState' portion of Redux Store
export const GlobalStateReducer = (state: GlobalState = INITIAL_GLOBAL_STATE, action: KialiAppAction): GlobalState => {
  switch (action.type) {
    case getType(GlobalActions.incrementLoadingCounter):
      return updateState(state, { loadingCounter: state.loadingCounter + 1 });
    case getType(GlobalActions.decrementLoadingCounter):
      return updateState(state, { loadingCounter: Math.max(0, state.loadingCounter - 1) });
    case getType(GlobalActions.setPageVisibilityHidden):
      return updateState(state, { isPageVisible: false });
    case getType(GlobalActions.setPageVisibilityVisible):
      return updateState(state, { isPageVisible: true });
    case getType(GlobalActions.setKiosk): {
      const kiosk = action.payload;
      return updateState(state, { kiosk: kiosk });
    }
    case getType(GlobalActions.setKioskData): {
      const kioskData = action.payload;
      return updateState(state, { kioskData: kioskData });
    }
    case getType(GlobalActions.setContrastMode): {
      const contrastMode = action.payload;
      return updateState(state, { contrastMode: contrastMode });
    }
    case getType(GlobalActions.setLanguage): {
      const language = action.payload;
      return updateState(state, { language: language });
    }
    case getType(GlobalActions.setColorScheme): {
      const colorScheme = action.payload;
      return updateState(state, { colorScheme: colorScheme });
    }
    case getType(GlobalActions.setTheme): {
      const theme = action.payload;
      return updateState(state, { theme: theme });
    }
    case getType(GlobalActions.setPreferencesOpen):
      return updateState(state, {
        preferencesOpen: action.payload,
        ...(action.payload ? {} : { preferencesSection: undefined })
      });
    case getType(GlobalActions.setPreferencesSection):
      return updateState(state, { preferencesSection: action.payload });
    case getType(GlobalActions.systemAppearanceChanged):
      return updateState(state, { systemAppearanceRevision: state.systemAppearanceRevision + 1 });
    default:
      return state;
  }
};
