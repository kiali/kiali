import { TextInputTypes } from '@patternfly/react-core';
import { homeCluster, isMultiCluster } from 'config/ServerConfig';
import { identity } from 'lodash-es';
import type { RunnableFilter } from 'types/Filters';
import { AllFilterTypes, FILTER_ACTION_APPEND, filterText } from 'types/Filters';
import { matchesProblemSearch, troubleshootingResourceTypeLabels } from './partitionTroubleshooting';
import type { TroubleshootingListItem } from './TroubleshootingListConfig';
import { troubleshootingCategoryLabels, troubleshootingSeverityLabels } from './TroubleshootingListConfig';

export const troubleshootingListFilters = (
  translateFn: (key: string) => string,
  multiCluster: boolean = isMultiCluster
): RunnableFilter<TroubleshootingListItem>[] => {
  const categories = troubleshootingCategoryLabels(identity);
  const severities = troubleshootingSeverityLabels(identity);
  const resourceTypes = troubleshootingResourceTypeLabels(identity);

  return [
    {
      action: FILTER_ACTION_APPEND,
      category: filterText('Text'),
      filterType: TextInputTypes.text,
      filterValues: [],
      placeholder: translateFn('Filter by text substring'),
      run: (item, active) =>
        active.filters.some(({ value }) => matchesProblemSearch(item.problem, value.trim().toLowerCase())),
      urlParam: 'search'
    },
    {
      action: FILTER_ACTION_APPEND,
      category: filterText('Severity'),
      filterType: AllFilterTypes.select,
      filterValues: Object.entries(severities).map(([id, title]) => ({ id, title })),
      placeholder: translateFn('Filter by Severity'),
      run: (item, active) => active.filters.some(({ value }) => value === item.problem.severity),
      useOptionIds: true
    },
    {
      action: FILTER_ACTION_APPEND,
      category: filterText('Category'),
      filterType: AllFilterTypes.select,
      filterValues: Object.entries(categories).map(([id, title]) => ({ id, title })),
      placeholder: translateFn('Filter by Category'),
      run: (item, active) => active.filters.some(({ value }) => value === item.problem.category),
      useOptionIds: true
    },
    ...(multiCluster
      ? [
          {
            action: FILTER_ACTION_APPEND,
            category: filterText('Cluster'),
            filterType: TextInputTypes.text,
            filterValues: [],
            placeholder: translateFn('Filter by Cluster'),
            run: (item: TroubleshootingListItem, active: { filters: Array<{ value: string }> }) =>
              active.filters.some(({ value }) =>
                (item.problem.cluster || homeCluster?.name || '').toLowerCase().includes(value.trim().toLowerCase())
              )
          }
        ]
      : []),
    {
      action: FILTER_ACTION_APPEND,
      category: filterText('Namespace'),
      filterType: TextInputTypes.text,
      filterValues: [],
      placeholder: translateFn('Filter by Namespace'),
      run: (item, active) =>
        active.filters.some(({ value }) =>
          (item.problem.namespace ?? item.target.namespace ?? translateFn('Mesh-wide'))
            .toLowerCase()
            .includes(value.trim().toLowerCase())
        )
    },
    {
      action: FILTER_ACTION_APPEND,
      category: filterText('Resource Type'),
      filterType: AllFilterTypes.select,
      filterValues: Object.entries(resourceTypes).map(([id, title]) => ({ id, title })),
      placeholder: translateFn('Filter by Resource Type'),
      run: (item, active) => {
        const type = item.problem.resource?.type ?? item.target.resourceType ?? '';
        return active.filters.some(({ value }) => value === type);
      },
      useOptionIds: true
    }
  ];
};

const severityRank = (severity?: string): number => {
  switch (severity) {
    case 'critical':
      return 0;
    case 'warning':
      return 1;
    default:
      return 2;
  }
};

export const troubleshootingSorts: Record<string, (a: TroubleshootingListItem, b: TroubleshootingListItem) => number> =
  {
    severity: (a, b) => severityRank(a.problem.severity) - severityRank(b.problem.severity),
    category: (a, b) => {
      const labels = troubleshootingCategoryLabels();
      return (labels[a.problem.category] ?? a.problem.category).localeCompare(
        labels[b.problem.category] ?? b.problem.category
      );
    },
    cl: (a, b) =>
      (a.problem.cluster || homeCluster?.name || '').localeCompare(b.problem.cluster || homeCluster?.name || ''),
    ns: (a, b) =>
      (a.problem.namespace || a.target.namespace || '').localeCompare(b.problem.namespace || b.target.namespace || ''),
    resource: (a, b) => a.name.localeCompare(b.name),
    problem: (a, b) =>
      (a.problem.title || a.problem.problem).localeCompare(b.problem.title || b.problem.problem) ||
      a.problem.problem.localeCompare(b.problem.problem)
  };
