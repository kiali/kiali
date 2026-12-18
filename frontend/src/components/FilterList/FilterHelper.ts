import { camelCase } from 'lodash-es';
import { URLParam, HistoryManager, location, navigateApp } from '../../app/History';
import { config } from '../../config';
import type { ActiveFilter, ActiveFiltersInfo, FilterType, LabelOperation, RunnableFilter } from '../../types/Filters';
import { DEFAULT_LABEL_OPERATION, ID_LABEL_OPERATION } from '../../types/Filters';
import type { SortField } from '../../types/SortFilters';
import { t } from 'utils/I18nUtils';

export const perPageOptions: number[] = [5, 10, 15];
const defaultDuration = 600;
const defaultRefreshInterval = config.toolbar.defaultRefreshInterval;

const getFilterUrlParam = (filter: FilterType): string => filter.urlParam ?? camelCase(filter.category);

const getStoredFilterValue = (filter: FilterType, value: string): string => {
  if (!filter.useOptionIds || filter.filterValues.some(option => option.id === value)) {
    return value;
  }

  // Accept labels saved by older URLs in English or in the current language.
  return filter.filterValues.find(option => option.title === value || t(option.title) === value)?.id ?? value;
};

export const getFiltersFromURL = (
  filterTypes: FilterType[],
  urlParams = new URLSearchParams(location.getSearch())
): ActiveFiltersInfo => {
  const activeFilters: ActiveFilter[] = [];
  filterTypes.forEach(filter => {
    const urlValues = urlParams.getAll(getFilterUrlParam(filter));
    const values = filter.useOptionIds
      ? new Set(urlValues.map(value => getStoredFilterValue(filter, value)))
      : urlValues;
    values.forEach(value => {
      activeFilters.push({
        category: filter.category,
        value: value
      });
    });
  });

  return {
    filters: activeFilters,
    op: (urlParams.get(ID_LABEL_OPERATION) as LabelOperation) || DEFAULT_LABEL_OPERATION
  };
};

export const setFiltersToURL = (
  filterTypes: FilterType[],
  filters: ActiveFiltersInfo,
  options?: { replace?: boolean }
): ActiveFiltersInfo => {
  const urlParams = new URLSearchParams(location.getSearch());

  filterTypes.forEach(type => {
    urlParams.delete(getFilterUrlParam(type));
  });

  // Remove manually the special Filter opLabel
  urlParams.delete('opLabel');
  const cleanFilters: ActiveFilter[] = [];

  filters.filters.forEach(activeFilter => {
    const filterType = filterTypes.find(filter => filter.category === activeFilter.category);

    if (!filterType) {
      return;
    }

    const value = getStoredFilterValue(filterType, activeFilter.value);
    cleanFilters.push({ ...activeFilter, value });
    urlParams.append(getFilterUrlParam(filterType), value);
  });

  urlParams.append(ID_LABEL_OPERATION, filters.op);

  // Resetting pagination when filters change
  void navigateApp(`${location.getPathname()}?${urlParams.toString()}`, options);
  return { filters: cleanFilters, op: filters.op || DEFAULT_LABEL_OPERATION };
};

export const filtersMatchURL = (filterTypes: FilterType[], filters: ActiveFiltersInfo): boolean => {
  // This can probably be improved and/or simplified?
  const fromFilters: Map<string, string[]> = new Map<string, string[]>();

  filters.filters.forEach(activeFilter => {
    const existingValue = fromFilters.get(activeFilter.category) || [];
    fromFilters.set(activeFilter.category, existingValue.concat(activeFilter.value));
  });

  const fromURL: Map<string, string[]> = new Map<string, string[]>();
  const urlParams = new URLSearchParams(location.getSearch());

  filterTypes.forEach(filter => {
    const values = urlParams.getAll(getFilterUrlParam(filter));

    if (values.length > 0) {
      const existing = fromURL.get(camelCase(filter.category)) ?? [];
      fromURL.set(filter.category, existing.concat(values));
    }
  });

  if (fromFilters.size !== fromURL.size) {
    return false;
  }

  let equalFilters = true;

  fromFilters.forEach((filterValues, filterName) => {
    const aux = fromURL.get(filterName) ?? [];

    equalFilters =
      equalFilters && filterValues.every(value => aux.includes(value)) && filterValues.length === aux.length;
  });

  return equalFilters;
};

export const isCurrentSortAscending = (): boolean => {
  return (HistoryManager.getParam(URLParam.DIRECTION) ?? 'asc') === 'asc';
};

export const currentDuration = (): number => {
  return HistoryManager.getDuration() || defaultDuration;
};

export const currentRefreshInterval = (): number => {
  const refreshInterval = HistoryManager.getNumericParam(URLParam.REFRESH_INTERVAL);

  if (refreshInterval === undefined) {
    return defaultRefreshInterval;
  }

  return refreshInterval;
};

export const currentSortField = <T>(sortFields: SortField<T>[]): SortField<T> => {
  const queriedSortedField = HistoryManager.getParam(URLParam.SORT) || sortFields[0].param;

  return (
    sortFields.find(sortField => {
      return sortField.param === queriedSortedField;
    }) ?? sortFields[0]
  );
};

export const compareNullable = <T>(a: T | undefined, b: T | undefined, safeComp: (a2: T, b2: T) => number): number => {
  if (!a) {
    return !b ? 0 : 1;
  }
  if (!b) {
    return -1;
  }
  return safeComp(a, b);
};

export const runFilters = <T>(items: T[], filters: RunnableFilter<T>[], active: ActiveFiltersInfo): T[] => {
  return filters.reduce((i, f) => runOneFilter(i, f, active), items);
};

const runOneFilter = <T>(items: T[], filter: RunnableFilter<T>, active: ActiveFiltersInfo): T[] => {
  const relatedActive = { filters: active.filters.filter(af => af.category === filter.category), op: active.op };

  if (relatedActive.filters.length) {
    return items.filter(item => filter.run(item, relatedActive));
  }

  return items;
};
