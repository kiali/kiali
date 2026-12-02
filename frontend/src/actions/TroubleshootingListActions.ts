import type { ActionType } from 'types/typesafeActionsLegacy';
import { createStandardAction } from 'types/typesafeActionsLegacy';
import { ActionKeys } from './ActionKeys';

export const TroubleshootingListActions = {
  setColumnOrder: createStandardAction(ActionKeys.TROUBLESHOOTING_LIST_SET_COLUMN_ORDER)<string[]>(),
  setHiddenColumns: createStandardAction(ActionKeys.TROUBLESHOOTING_LIST_SET_HIDDEN_COLUMNS)<string[]>()
};

export type TroubleshootingListAction = ActionType<typeof TroubleshootingListActions>;
