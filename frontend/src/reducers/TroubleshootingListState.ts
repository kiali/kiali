import type { KialiAppAction } from 'actions/KialiAppAction';
import { TroubleshootingListActions } from 'actions/TroubleshootingListActions';
import type { TroubleshootingListState } from 'store/Store';
import { getType } from 'types/typesafeActionsLegacy';
import { updateState } from 'utils/Reducer';

export const INITIAL_TROUBLESHOOTING_LIST_STATE: TroubleshootingListState = {
  columnOrder: [],
  hiddenColumnIds: []
};

export const TroubleshootingListStateReducer = (
  state: TroubleshootingListState = INITIAL_TROUBLESHOOTING_LIST_STATE,
  action: KialiAppAction
): TroubleshootingListState => {
  switch (action.type) {
    case getType(TroubleshootingListActions.setColumnOrder):
      return updateState(state, { columnOrder: action.payload });
    case getType(TroubleshootingListActions.setHiddenColumns):
      return updateState(state, { hiddenColumnIds: action.payload });
    default:
      return state;
  }
};
