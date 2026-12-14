import {
  Bullseye,
  Button,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  Flex,
  Label,
  LabelGroup,
  Spinner,
  Switch,
  ToolbarItem,
  Tooltip
} from '@patternfly/react-core';
import { ActionsColumn, SortByDirection } from '@patternfly/react-table';
import type { IAction } from '@patternfly/react-table';
import { ChatAIActions } from 'actions/ChatAIActions';
import { URLParam } from 'app/History';
import { DefaultSecondaryMasthead } from 'components/DefaultSecondaryMasthead/DefaultSecondaryMasthead';
import { getFiltersFromURL, runFilters, setFiltersToURL } from 'components/FilterList/FilterHelper';
import type { ActiveFiltersInfo } from 'types/Filters';
import { ID_LABEL_OPERATION } from 'types/Filters';
import { ManagedListColumnsModal } from 'components/Filters/ManagedListColumnsModal';
import { FilterSelected, StatefulFilters } from 'components/Filters/StatefulFilters';
import { RenderContent } from 'components/Nav/Page';
import { Refresh } from 'components/Refresh/Refresh';
import { VirtualList } from 'components/VirtualList/VirtualList';
import { RefreshIntervalManual } from 'config/Config';
import { Paths } from 'config/Paths';
import { homeCluster, isMultiCluster } from 'config/ServerConfig';
import { troubleshootingListColumnsPreset } from 'hooks/managedListColumnsPresets';
import { useManualRefreshState, useRefreshInterval } from 'hooks/refresh';
import { useKialiDispatch, useKialiSelector } from 'hooks/redux';
import { syncManagedListColumnsFromURL } from 'hooks/useManagedListColumns';
import * as React from 'react';
import { useStore } from 'react-redux';
import { useLocation, useNavigate, useNavigationType } from 'react-router';
import { loadTroubleshootingScan } from 'services/AiTroubleshooting';
import type { KialiAppState } from 'store/Store';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import { useKialiTranslation } from 'utils/I18nUtils';
import {
  countActiveHideRules,
  getProblemHideReasons,
  getResourceTypeDisplayLabel,
  getRuleDisplayLabel,
  parseTroubleshootingTarget,
  partitionTroubleshootingProblems
} from './partitionTroubleshooting';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { TroubleshootingFixAction } from './TroubleshootingFixAction';
import { TroubleshootingHideSelector } from './TroubleshootingHideSelector';
import { toTroubleshootingListItems } from './TroubleshootingListConfig';
import { troubleshootingListFilters, troubleshootingSorts } from './TroubleshootingListFilters';

const listWrapperStyle = kialiStyle({
  display: 'flex',
  flex: 1,
  flexDirection: 'column',
  minHeight: 0
});

const listStyle = kialiStyle({
  $nest: {
    '& .pf-v6-c-table': { minWidth: '48rem' },
    '& th .pf-v6-c-table__button-content': { gridTemplateColumns: 'max-content max-content' },
    '& th .pf-v6-c-table__sort-indicator': { marginInlineStart: PFSpacer.xs },
    '& tbody td': { verticalAlign: 'middle' }
  }
});

const toolbarControlsStyle = kialiStyle({
  alignItems: 'center',
  display: 'flex',
  flexWrap: 'wrap',
  gap: PFSpacer.md
});

const croppedProblemLabelStyle = kialiStyle({
  display: 'inline-block',
  maxWidth: '22ch',
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  verticalAlign: 'bottom',
  whiteSpace: 'nowrap'
});

export const TroubleshootingListPage: React.FC = () => {
  const { t } = useKialiTranslation();
  const dispatch = useKialiDispatch();
  const store = useStore<KialiAppState>();
  const { key, pathname, search } = useLocation();
  const navigate = useNavigate();
  const navigationType = useNavigationType();
  const loaded = useManualRefreshState();
  const { lastRefreshAt, refreshInterval } = useRefreshInterval();
  const { error, hideRules, loaded: scanLoaded, problems } = useKialiSelector(state => state.ai.troubleshooting);

  const { columnOrder, hiddenColumnIds } = useKialiSelector(state => state.troubleshootingList);
  const [showColumnManagement, setShowColumnManagement] = React.useState(false);
  const hiddenColumns = isMultiCluster ? hiddenColumnIds : [...hiddenColumnIds, 'cluster'];

  React.useEffect(() => {
    syncManagedListColumnsFromURL({
      ...troubleshootingListColumnsPreset,
      ...store.getState().troubleshootingList,
      dispatch
    });
  }, [dispatch, store]);

  const filters = React.useMemo(() => troubleshootingListFilters(t), [t]);
  const urlFilters = React.useMemo(() => getFiltersFromURL(filters, new URLSearchParams(search)), [filters, search]);
  const [filterOverride, setFilterOverride] = React.useState<{ filters: ActiveFiltersInfo; locationKey: string }>();
  if (filterOverride && filterOverride.locationKey !== key) {
    setFilterOverride(undefined);
  }
  const activeFilters = filterOverride?.locationKey === key ? filterOverride.filters : urlFilters;
  const params = new URLSearchParams(search);
  const hasUrlFilters = urlFilters.filters.length > 0 || params.has(ID_LABEL_OPERATION);
  const enteringPageRef = React.useRef(true);

  React.useEffect(() => {
    const justEntered = enteringPageRef.current;
    enteringPageRef.current = false;

    // A fresh menu entry can reuse the last selection. History entries already describe their filters.
    if (justEntered && navigationType !== 'POP' && !hasUrlFilters) {
      const remembered = FilterSelected.getSelected(Paths.TROUBLESHOOTING);
      if (remembered.filters.length > 0) {
        setFiltersToURL(filters, remembered, { replace: true });
        return;
      }
    }

    FilterSelected.setSelected(activeFilters, Paths.TROUBLESHOOTING);
  }, [activeFilters, filters, hasUrlFilters, navigationType]);

  const showIgnored = params.get(URLParam.SHOW_IGNORED) === 'true';
  const requestedSort = params.get(URLParam.SORT) ?? '';
  const sortParam = Object.hasOwn(troubleshootingSorts, requestedSort) ? requestedSort : 'severity';
  const direction =
    params.get(URLParam.DIRECTION) === SortByDirection.desc ? SortByDirection.desc : SortByDirection.asc;

  React.useEffect(() => {
    if (!loaded) {
      return;
    }

    let current = true;
    void loadTroubleshootingScan(dispatch, () => current);
    return () => {
      current = false;
    };
  }, [dispatch, lastRefreshAt, loaded]);

  const partitioned = React.useMemo(() => partitionTroubleshootingProblems(problems, hideRules), [problems, hideRules]);

  const hiddenRows = React.useMemo(() => toTroubleshootingListItems(partitioned.hidden), [partitioned.hidden]);
  const activeHideRuleCount = countActiveHideRules(hideRules);

  const rows = React.useMemo(() => {
    if (error) {
      return [];
    }

    const items = showIgnored ? hiddenRows : toTroubleshootingListItems(partitioned.visible);
    const compare = troubleshootingSorts[sortParam];
    return [...runFilters(items, filters, activeFilters)].sort((a, b) => {
      const primaryOrder = direction === SortByDirection.asc ? compare(a, b) : compare(b, a);
      if (primaryOrder !== 0) {
        return primaryOrder;
      }
      return (
        (a.problem.title || a.problem.problem).localeCompare(b.problem.title || b.problem.problem) ||
        a.rowKey.localeCompare(b.rowKey)
      );
    });
  }, [activeFilters, direction, error, filters, hiddenRows, partitioned.visible, showIgnored, sortParam]);

  const hiddenProblemsByTitle = React.useMemo(() => {
    const problemById = new Map(problems.map(problem => [problem.id, problem]));
    const groups = new Map<string, { id: string; problem?: TroubleshootingProblem }[]>();

    hideRules.problemIds.forEach(id => {
      const problem = problemById.get(id);
      const title = problem?.title || problem?.problem || id;
      const entries = groups.get(title) ?? [];
      entries.push({ id, problem });
      groups.set(title, entries);
    });

    return Array.from(groups);
  }, [hideRules.problemIds, problems]);

  const handleUnhideAll = (): void => {
    dispatch(ChatAIActions.clearTroubleshootingHideRules());
  };

  const actions = rows.map(({ problem, rowKey, target }) => {
    const cluster = problem.cluster || homeCluster?.name;
    const namespace = problem.namespace || target.namespace;
    const resourceType = problem.resource?.type ?? target.resourceType;
    const items: IAction[] = [];

    if (!showIgnored) {
      items.push({
        title: t('Hide this problem'),
        onClick: () => dispatch(ChatAIActions.hideTroubleshootingProblem(problem.id))
      });
      if (problem.ruleId) {
        items.push({
          title: t('Hide similar problems ({{rule}})', { rule: getRuleDisplayLabel(problem.ruleId, t) }),
          onClick: () => dispatch(ChatAIActions.hideTroubleshootingRule(problem.ruleId))
        });
      }
      if (isMultiCluster && cluster) {
        items.push({
          title: t('Hide cluster "{{cluster}}"', { cluster }),
          onClick: () => dispatch(ChatAIActions.hideTroubleshootingCluster(cluster))
        });
      }
      if (namespace) {
        items.push({
          title: t('Hide namespace "{{ns}}"', { ns: namespace }),
          onClick: () => dispatch(ChatAIActions.hideTroubleshootingNamespace(namespace))
        });
      }
      if (resourceType) {
        items.push({
          title: t('Hide all {{type}} problems', { type: getResourceTypeDisplayLabel(resourceType, t) }),
          onClick: () => dispatch(ChatAIActions.hideTroubleshootingResourceType(resourceType))
        });
      }
    } else {
      const reasons = getProblemHideReasons(problem, hideRules);
      reasons.forEach(reason => {
        switch (reason.kind) {
          case 'problem':
            items.push({
              title: t('Unhide this problem'),
              onClick: () => dispatch(ChatAIActions.showTroubleshootingProblem(reason.value))
            });
            break;
          case 'rule':
            items.push({
              title: t('Unhide similar problems ({{rule}})', { rule: getRuleDisplayLabel(reason.value, t) }),
              onClick: () => dispatch(ChatAIActions.showTroubleshootingRule(reason.value))
            });
            break;
          case 'cluster':
            items.push({
              title: t('Unhide cluster "{{cluster}}"', { cluster: reason.value }),
              onClick: () => dispatch(ChatAIActions.showTroubleshootingCluster(reason.value))
            });
            break;
          case 'namespace':
            items.push({
              title: t('Unhide namespace "{{ns}}"', { ns: reason.value }),
              onClick: () => dispatch(ChatAIActions.showTroubleshootingNamespace(reason.value))
            });
            break;
          case 'resourceType':
            items.push({
              title: t('Unhide all {{type}} problems', { type: getResourceTypeDisplayLabel(reason.value, t) }),
              onClick: () => dispatch(ChatAIActions.showTroubleshootingResourceType(reason.value))
            });
            break;
        }
      });
    }

    return (
      <Flex
        alignItems={{ default: 'alignItemsCenter' }}
        flexWrap={{ default: 'nowrap' }}
        key={rowKey}
        spaceItems={{ default: 'spaceItemsNone' }}
      >
        <TroubleshootingFixAction dataTest="ai-troubleshooting-fix-with-ai" problem={problem} />
        <ActionsColumn items={items} />
      </Flex>
    );
  });

  const emptyState = (): React.ReactNode => {
    if (!scanLoaded && !error) {
      return (
        <Bullseye data-test="ai-troubleshooting-loading">
          <Spinner aria-label={t('Loading')} size="xl" />
        </Bullseye>
      );
    }

    if (error) {
      return (
        <EmptyState headingLevel="h5" titleText={t('Unable to load troubleshooting')}>
          <EmptyStateBody>{error}</EmptyStateBody>
        </EmptyState>
      );
    }

    if (showIgnored && hiddenRows.length === 0) {
      return <EmptyState headingLevel="h5" titleText={t('No hidden problems')} />;
    }

    if (problems.length === 0) {
      return (
        <EmptyState headingLevel="h5" titleText={t('No mesh issues found')}>
          <EmptyStateBody>{t('The mesh scan did not report any issues.')}</EmptyStateBody>
        </EmptyState>
      );
    }

    if (!showIgnored && partitioned.visible.length === 0 && hiddenRows.length > 0) {
      return (
        <EmptyState headingLevel="h5" titleText={t('All problems are currently hidden')}>
          <EmptyStateBody>
            {t('Active hide rules are hiding all {{count}} detected problems.', { count: hiddenRows.length })}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>
              <Button data-test="troubleshooting-empty-clear-rules" onClick={handleUnhideAll} variant="link">
                {t('Clear all hide rules')}
              </Button>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      );
    }

    const title =
      activeFilters.filters.length > 0 ? t('No problems match the selected filters') : t('No active problems');
    return <EmptyState headingLevel="h5" titleText={title} />;
  };

  const hiddenFiltersRowContent =
    activeHideRuleCount > 0 ? (
      <ToolbarItem columnGap={{ default: 'columnGapSm' }} data-test="troubleshooting-active-hide-rules">
        <LabelGroup
          categoryName={t('Hide:')}
          collapsedText={t('${remaining} more')}
          expandedText={t('Show less')}
          numLabels={10}
        >
          {(hideRules.clusters ?? []).map(cluster => (
            <Label
              closeBtnProps={{ 'aria-label': t('Unhide cluster {{cluster}}', { cluster }) }}
              key={`bar-cluster-${cluster}`}
              onClose={() => dispatch(ChatAIActions.showTroubleshootingCluster(cluster))}
            >
              {t('Cluster: {{cluster}}', { cluster })}
            </Label>
          ))}
          {hideRules.namespaces.map(ns => (
            <Label
              closeBtnProps={{ 'aria-label': t('Unhide namespace {{ns}}', { ns }) }}
              key={`bar-ns-${ns}`}
              onClose={() => dispatch(ChatAIActions.showTroubleshootingNamespace(ns))}
            >
              {t('Namespace: {{ns}}', { ns })}
            </Label>
          ))}
          {hideRules.resourceTypes.map(typeKey => (
            <Label
              closeBtnProps={{ 'aria-label': t('Unhide resource type {{type}}', { type: typeKey }) }}
              key={`bar-type-${typeKey}`}
              onClose={() => dispatch(ChatAIActions.showTroubleshootingResourceType(typeKey))}
            >
              {t('Resource / Component: {{type}}', { type: getResourceTypeDisplayLabel(typeKey, t) })}
            </Label>
          ))}
          {hideRules.ruleIds.map(ruleId => (
            <Label
              closeBtnProps={{ 'aria-label': t('Unhide rule {{ruleId}}', { ruleId }) }}
              key={`bar-rule-${ruleId}`}
              onClose={() => dispatch(ChatAIActions.showTroubleshootingRule(ruleId))}
            >
              {getRuleDisplayLabel(ruleId, t)}
            </Label>
          ))}
          {hiddenProblemsByTitle.map(([title, entries]) => {
            const ids = entries.map(({ id }) => id);
            const count = ids.length;
            const closeLabel =
              count > 1
                ? t('Unhide {{count}} problems with title {{title}}', { count, title })
                : t('Unhide problem {{id}}', { id: ids[0] });
            const tooltipContent = (
              <div>
                <div>{title}</div>
                {entries.map(({ id, problem }) => {
                  const parsed = problem ? parseTroubleshootingTarget(problem) : undefined;
                  const cluster = problem?.cluster || homeCluster?.name;
                  const namespace = problem?.namespace || parsed?.namespace;
                  const resource = parsed?.name || problem?.resource?.name || problem?.target;
                  const location = [cluster, namespace, resource].filter(Boolean).join('/');

                  return (
                    <div key={id}>
                      {location && <div>{location}</div>}
                      <div>{t('ID: {{id}}', { id })}</div>
                    </div>
                  );
                })}
              </div>
            );

            return (
              <Tooltip content={tooltipContent} key={`bar-prob-${title}`}>
                <Label
                  closeBtnProps={{ 'aria-label': closeLabel }}
                  onClose={() => dispatch(ChatAIActions.showTroubleshootingProblem(ids))}
                >
                  <span className={croppedProblemLabelStyle}>{title}</span>
                  {count > 1 && <span> ({count})</span>}
                </Label>
              </Tooltip>
            );
          })}
        </LabelGroup>
        <Button isInline variant="link" onClick={handleUnhideAll}>
          {t('Unhide all')}
        </Button>
      </ToolbarItem>
    ) : undefined;

  return (
    <div className={listWrapperStyle} data-test="ai-troubleshooting">
      <DefaultSecondaryMasthead
        hideNamespaceSelector
        rightToolbar={<Refresh disabled={false} id="troubleshooting-list-refresh" manageURL={true} />}
      />
      <RenderContent>
        <VirtualList
          actions={actions}
          className={listStyle}
          columnOrder={columnOrder}
          emptyState={emptyState()}
          hiddenColumns={hiddenColumns}
          loaded={loaded}
          refreshInterval={loaded ? refreshInterval : RefreshIntervalManual}
          rows={rows}
          sortBy={{ direction, param: sortParam }}
          type="troubleshooting"
        >
          <StatefulFilters
            additionalFilterRowContent={hiddenFiltersRowContent}
            columnManagement
            columnManagementButtonTestId="troubleshooting-manage-columns"
            columnManagementLast
            compactFilterInputSpacing
            initialFilters={filters}
            onColumnManagementClick={() => setShowColumnManagement(true)}
            onFilterChange={nextFilters => setFilterOverride({ filters: nextFilters, locationKey: key })}
            urlFilters={activeFilters}
          >
            <div className={toolbarControlsStyle} data-test="ai-troubleshooting-toolbar-controls">
              <TroubleshootingHideSelector hideRules={hideRules} problems={problems} />
              <Switch
                data-test="troubleshooting-list-show-ignored"
                id="troubleshooting-list-show-ignored"
                isChecked={showIgnored}
                label={t('Show only Hidden ({{count}})', { count: hiddenRows.length })}
                onChange={(_event, checked) => {
                  // Use the ambient React Router navigate (Console in OSSMC, Kiali
                  // standalone otherwise). HistoryManager's separate createBrowserRouter
                  // does not update Console's useLocation, so the switch looked stuck.
                  const next = new URLSearchParams(search);
                  if (checked) {
                    next.set(URLParam.SHOW_IGNORED, 'true');
                  } else {
                    next.delete(URLParam.SHOW_IGNORED);
                  }
                  const query = next.toString();
                  navigate({ pathname, search: query ? `?${query}` : '' }, { replace: true });
                }}
              />
            </div>
          </StatefulFilters>
        </VirtualList>
      </RenderContent>
      {showColumnManagement && (
        <ManagedListColumnsModal
          {...troubleshootingListColumnsPreset}
          columnOrder={columnOrder}
          dispatch={dispatch}
          hiddenColumnIds={hiddenColumnIds}
          isOpen={showColumnManagement}
          onClose={() => setShowColumnManagement(false)}
        />
      )}
    </div>
  );
};
