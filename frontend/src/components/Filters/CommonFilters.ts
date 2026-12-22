import { t } from 'utils/I18nUtils';
import type { FilterType, FilterValue, ActiveFiltersInfo } from '../../types/Filters';
import { FILTER_ACTION_APPEND, FILTER_ACTION_UPDATE, AllFilterTypes, filterText } from '../../types/Filters';
import type { Status } from '../../types/Health';
import { HEALTHY, DEGRADED, FAILURE, NA } from '../../types/Health';
import { removeDuplicatesArray } from '../../utils/Common';

const healthStatuses: Status[] = [HEALTHY, DEGRADED, FAILURE, NA];

export const presenceValues: FilterValue[] = [
  {
    id: 'Present',
    title: t('Present')
  },
  {
    id: 'Not Present',
    title: t('Not Present')
  }
];

export const istioSidecarFilter: FilterType = {
  category: filterText('Istio Sidecar'),
  placeholder: filterText('Filter by Istio Sidecar Validation'),
  filterType: AllFilterTypes.select,
  action: FILTER_ACTION_UPDATE,
  filterValues: presenceValues
};

export const healthFilter: FilterType = {
  category: filterText('Health'),
  placeholder: filterText('Filter by Health'),
  filterType: AllFilterTypes.select,
  action: FILTER_ACTION_APPEND,
  filterValues: healthStatuses.map(({ id, name }) => ({ id, title: name }))
};

export const labelFilter: FilterType = {
  category: filterText('Label'),
  placeholder: filterText('Filter by Label'),
  filterType: AllFilterTypes.label,
  action: FILTER_ACTION_APPEND,
  filterValues: []
};

export const getFilterSelectedValues = (filter: FilterType, activeFilters: ActiveFiltersInfo): string[] => {
  const selected: string[] = activeFilters.filters
    .filter(activeFilter => activeFilter.category === filter.category)
    .map(activeFilter => activeFilter.value);
  return removeDuplicatesArray(selected);
};

export const getPresenceFilterValue = (filter: FilterType, activeFilters: ActiveFiltersInfo): boolean | undefined => {
  const presenceFilters = activeFilters.filters.filter(activeFilter => activeFilter.category === filter.category);

  if (presenceFilters.length > 0) {
    return presenceFilters[0].value === 'Present';
  }
  return undefined;
};

// filterByHealth filters items by their backend-provided health status.
// Matches against both Status.id and Status.name to handle values stored as
// translated titles (from dropdown selection) or raw IDs (from URL params).
export const filterByHealth = (items: any[], filterValues: string[]): any[] => {
  const matchingIds = new Set(
    healthStatuses.filter(s => filterValues.includes(s.id) || filterValues.includes(s.name)).map(s => s.id)
  );
  return items.filter(itemWithHealth => matchingIds.has(itemWithHealth.health.getStatus().id));
};
