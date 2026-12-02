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
import { HistoryManager, URLParam } from 'app/History';
import { DefaultSecondaryMasthead } from 'components/DefaultSecondaryMasthead/DefaultSecondaryMasthead';
import { getFiltersFromURL, runFilters } from 'components/FilterList/FilterHelper';
import type { ActiveFiltersInfo } from 'types/Filters';
import { StatefulFilters } from 'components/Filters/StatefulFilters';
import { RenderContent } from 'components/Nav/Page';
import { Refresh } from 'components/Refresh/Refresh';
import { VirtualList } from 'components/VirtualList/VirtualList';
import { RefreshIntervalManual } from 'config/Config';
import { homeCluster } from 'config/ServerConfig';
import { useManualRefreshState, useRefreshInterval } from 'hooks/refresh';
import { useKialiDispatch, useKialiSelector } from 'hooks/redux';
import * as React from 'react';
import { useLocation } from 'react-router';
import { loadTroubleshootingScan } from 'services/AiTroubleshooting';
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
  const { search } = useLocation();
  const loaded = useManualRefreshState();
  const { lastRefreshAt, refreshInterval } = useRefreshInterval();
  const { error, hideRules, loaded: scanLoaded, problems } = useKialiSelector(state => state.ai.troubleshooting);

  const filters = React.useMemo(() => troubleshootingListFilters(t), [t]);
  const urlFilters = React.useMemo(() => getFiltersFromURL(filters, new URLSearchParams(search)), [filters, search]);
  const [filterOverride, setFilterOverride] = React.useState<{ filters: ActiveFiltersInfo; search: string }>();
  const activeFilters = filterOverride?.search === search ? filterOverride.filters : urlFilters;
  const params = new URLSearchParams(search);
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

  const problemById = React.useMemo(() => {
    const map = new Map<string, TroubleshootingProblem>();
    problems.forEach(p => map.set(p.id, p));
    return map;
  }, [problems]);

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
      if (cluster) {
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
              <Button
                data-test="troubleshooting-empty-clear-rules"
                onClick={() => dispatch(ChatAIActions.clearTroubleshootingHideRules())}
                variant="link"
              >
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
      <ToolbarItem data-test="troubleshooting-active-hide-rules">
        <LabelGroup categoryName={t('Hidden filters:')} numLabels={10}>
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
              {t('Rule: {{rule}}', { rule: getRuleDisplayLabel(ruleId, t) })}
            </Label>
          ))}
          {hideRules.problemIds.map(id => {
            const problem = problemById.get(id);
            const title = problem ? problem.title || problem.problem : id;
            const parsed = problem ? parseTroubleshootingTarget(problem) : undefined;
            const cluster = problem?.cluster || homeCluster?.name;
            const namespace = problem?.namespace || parsed?.namespace;
            const resource = parsed?.name || problem?.resource?.name || problem?.target;
            const location = [cluster, namespace, resource].filter(Boolean).join('/');
            const tooltipContent = (
              <div>
                {problem && <div>{title}</div>}
                {location && <div>{location}</div>}
                <div>{t('ID: {{id}}', { id })}</div>
              </div>
            );

            return (
              <Tooltip content={tooltipContent} key={`bar-prob-${id}`}>
                <Label
                  closeBtnProps={{ 'aria-label': t('Unhide problem {{id}}', { id }) }}
                  onClose={() => dispatch(ChatAIActions.showTroubleshootingProblem(id))}
                >
                  <span className={croppedProblemLabelStyle}>{title}</span>
                </Label>
              </Tooltip>
            );
          })}
        </LabelGroup>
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
          emptyState={emptyState()}
          loaded={loaded}
          refreshInterval={loaded ? refreshInterval : RefreshIntervalManual}
          rows={rows}
          sortBy={{ direction, param: sortParam }}
          type="troubleshooting"
        >
          <StatefulFilters
            additionalFilterRowContent={hiddenFiltersRowContent}
            initialFilters={filters}
            onClearAllFilters={() => dispatch(ChatAIActions.clearTroubleshootingHideRules())}
            onFilterChange={nextFilters => setFilterOverride({ filters: nextFilters, search })}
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
                  if (checked) {
                    HistoryManager.setParam(URLParam.SHOW_IGNORED, 'true');
                  } else {
                    HistoryManager.deleteParam(URLParam.SHOW_IGNORED);
                  }
                }}
              />
            </div>
          </StatefulFilters>
        </VirtualList>
      </RenderContent>
    </div>
  );
};
