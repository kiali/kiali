import { TextInputTypes } from '@patternfly/react-core';

// FilterValue maps a Patternfly property. Modify with care.
export interface FilterValue {
  id: string;
  title: string;
}

enum NonInputTypes {
  typeAhead = 'typeahead',
  select = 'select',
  label = 'label',
  nsLabel = 'nsLabel'
}

export const AllFilterTypes = {
  ...TextInputTypes,
  ...NonInputTypes
};

// FilterType maps a Patternfly property. Modify with care.
export interface FilterType {
  action: string;
  category: string; // unique filter category name, should be suitable for display or URL query parameter
  filterType: NonInputTypes | TextInputTypes;
  filterValues: FilterValue[];
  loader?: () => Promise<FilterValue[]>;
  placeholder: string;
  urlParam?: string;
}

export interface RunnableFilter<T> extends FilterType {
  run: (item: T, filters: ActiveFiltersInfo) => boolean;
}

export const FILTER_ACTION_APPEND = 'append';
export const FILTER_ACTION_UPDATE = 'update';

export interface ActiveFilter {
  category: string;
  value: string;
}

export type LabelOperation = 'and' | 'or';
export const ID_LABEL_OPERATION = 'opLabel';
export const DEFAULT_LABEL_OPERATION: LabelOperation = 'or';

export interface ActiveFiltersInfo {
  filters: ActiveFilter[];
  op: LabelOperation;
}

export interface ToggleType {
  isChecked: boolean;
  label: string;
  name: string;
}

export type ActiveTogglesInfo = Map<string, boolean>;
