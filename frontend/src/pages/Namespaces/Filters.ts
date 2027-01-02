import { t } from 'utils/I18nUtils';
import type { ActiveFiltersInfo, RunnableFilter, FilterValue } from '../../types/Filters';
import { FILTER_ACTION_APPEND, AllFilterTypes, filterText } from '../../types/Filters';
import { DEGRADED, FAILURE, HEALTHY, NA, statusFromString } from '../../types/Health';
import type { NamespaceInfo } from '../../types/NamespaceInfo';
import { MTLSStatuses } from '../../types/TLSStatus';
import { TextInputTypes } from '@patternfly/react-core';
import { getNamespaceMode, isDataPlaneNamespace } from 'utils/NamespaceUtils';

export const nameFilter: RunnableFilter<NamespaceInfo> = {
  category: t('Namespace'),
  placeholder: t('Filter by Namespace'),
  filterType: TextInputTypes.text,
  action: FILTER_ACTION_APPEND,
  filterValues: [],
  run: (namespace: NamespaceInfo, filters: ActiveFiltersInfo) =>
    filters.filters.some(f => namespace.name.includes(f.value))
};

const mtlsValues: FilterValue[] = [
  { id: 'strict', title: t('Strict') },
  { id: 'permissive', title: t('Permissive') },
  { id: 'disable', title: t('Disabled') },
  { id: 'notApplicable', title: t('Not applicable') }
];

const statusMap = new Map<string, string>([
  [MTLSStatuses.ENABLED, t('Strict')],
  [MTLSStatuses.ENABLED_EXTENDED, t('Strict')],
  [MTLSStatuses.ENABLED_DEFAULT, t('Strict')],
  [MTLSStatuses.UNSET_INHERITED_STRICT, t('Strict')],

  [MTLSStatuses.PARTIALLY, t('Permissive')],
  [MTLSStatuses.PARTIALLY_DEFAULT, t('Permissive')],
  [MTLSStatuses.UNSET, t('Permissive')],
  [MTLSStatuses.UNSET_INHERITED_PERMISSIVE, t('Permissive')],
  [MTLSStatuses.UNSET_INHERITED_UNSET, t('Permissive')],
  [MTLSStatuses.NOT_ENABLED, t('Permissive')],

  [MTLSStatuses.DISABLED, t('Disabled')],
  [MTLSStatuses.UNSET_INHERITED_DISABLED, t('Disabled')]
]);

export const mtlsFilter: RunnableFilter<NamespaceInfo> = {
  category: filterText('mTLS'),
  placeholder: t('Filter by mTLS'),
  filterType: AllFilterTypes.select,
  action: FILTER_ACTION_APPEND,
  filterValues: mtlsValues,
  run: (ns: NamespaceInfo, filters: ActiveFiltersInfo) => {
    if (filters.filters.length === 0) {
      return true;
    }

    const isInMesh = !!ns.isControlPlane || isDataPlaneNamespace(ns) || !!ns.isAmbient;
    if (!isInMesh) {
      return filters.filters.some(f => f.value === t('Not applicable'));
    }

    const normalized = ns.tlsStatus ? statusMap.get(ns.tlsStatus.status) : undefined;
    if (!normalized) {
      return false;
    }

    return filters.filters.some(f => normalized === f.value);
  }
};

export const labelFilter: RunnableFilter<NamespaceInfo> = {
  category: t('Namespace Label'),
  placeholder: t('Filter by Namespace Label'),
  filterType: AllFilterTypes.nsLabel,
  action: FILTER_ACTION_APPEND,
  filterValues: [],
  run: (ns: NamespaceInfo, filters: ActiveFiltersInfo) => {
    return filters.filters.some(f => {
      if (f.value.includes('=')) {
        const [k, v] = f.value.split('=');
        return v.split(',').some(val => !!ns.labels && k in ns.labels && ns.labels[k].startsWith(val));
      } else {
        return !!ns.labels && Object.keys(ns.labels).some(label => label.startsWith(f.value));
      }
    });
  }
};

const healthValues: FilterValue[] = [
  { id: FAILURE.id, title: FAILURE.name },
  { id: DEGRADED.id, title: DEGRADED.name },
  { id: HEALTHY.id, title: HEALTHY.name },
  { id: NA.id, title: NA.name }
];

export enum NamespaceCategory {
  DATA_PLANE = 'Data plane',
  CONTROL_PLANE = 'Control plane'
}

export const getCategoryText = (isControlPlane?: boolean): string => {
  if (isControlPlane === true) {
    return t(NamespaceCategory.CONTROL_PLANE);
  }
  if (isControlPlane === false) {
    return t(NamespaceCategory.DATA_PLANE);
  }
  return t('Unknown');
};

export const getCategoryValue = (isControlPlane?: boolean, isDataPlane?: boolean): string | undefined => {
  // StatefulFilters stores translated titles as filter values, so we must return translated values here.
  if (isControlPlane === true) {
    return t(NamespaceCategory.CONTROL_PLANE);
  }
  if (isDataPlane === true) {
    return t(NamespaceCategory.DATA_PLANE);
  }
  return undefined;
};

export const healthFilter: RunnableFilter<NamespaceInfo> = {
  category: t('Health'),
  placeholder: t('Filter by Health'),
  filterType: AllFilterTypes.select,
  action: FILTER_ACTION_APPEND,
  filterValues: healthValues,
  run: (ns: NamespaceInfo, filters: ActiveFiltersInfo) => {
    if (filters.filters.length === 0) {
      return true;
    }

    const status = statusFromString(ns.worstStatus ?? 'NA');
    const option = healthValues.find(value => value.id === status.id);
    return (
      option !== undefined &&
      filters.filters.some(filter => filter.value === option.id || filter.value === option.title)
    );
  }
};

const categoryValues: FilterValue[] = [
  { id: NamespaceCategory.DATA_PLANE, title: t(NamespaceCategory.DATA_PLANE) },
  { id: NamespaceCategory.CONTROL_PLANE, title: t(NamespaceCategory.CONTROL_PLANE) }
];

export const categoryFilter: RunnableFilter<NamespaceInfo> = {
  category: t('Type'),
  placeholder: t('Filter by Type'),
  filterType: AllFilterTypes.select,
  action: FILTER_ACTION_APPEND,
  filterValues: categoryValues,
  run: (ns: NamespaceInfo, filters: ActiveFiltersInfo) => {
    if (filters.filters.length === 0) {
      return true;
    }

    const categoryValue = getCategoryValue(ns.isControlPlane, isDataPlaneNamespace(ns));
    if (!categoryValue) {
      return false;
    }
    return filters.filters.some(f => f.value === categoryValue);
  }
};

const modeValues: FilterValue[] = [
  { id: 'ambient', title: 'Ambient' },
  { id: 'sidecar', title: 'Sidecar' },
  { id: 'notApplicable', title: t('Not applicable') }
];

export const modeFilter: RunnableFilter<NamespaceInfo> = {
  category: t('Mode'),
  placeholder: t('Filter by Mode'),
  filterType: AllFilterTypes.select,
  action: FILTER_ACTION_APPEND,
  filterValues: modeValues,
  run: (ns: NamespaceInfo, filters: ActiveFiltersInfo) => {
    if (filters.filters.length === 0) {
      return true;
    }

    const mode = getNamespaceMode(ns);
    const modeId = mode === 'ambient' ? 'ambient' : mode === 'sidecar' ? 'sidecar' : 'notApplicable';
    const modeTitle = mode === 'ambient' ? 'Ambient' : mode === 'sidecar' ? 'Sidecar' : t('Not applicable');

    // Filters in URL usually use titles; accept both id/title for stability.
    return filters.filters.some(f => f.value === modeId || f.value === modeTitle);
  }
};

export const availableFilters: RunnableFilter<NamespaceInfo>[] = [
  nameFilter,
  healthFilter,
  categoryFilter,
  modeFilter,
  mtlsFilter,
  labelFilter
];
