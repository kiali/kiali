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
  Switch
} from '@patternfly/react-core';
import { EyeSlashIcon } from '@patternfly/react-icons';
import { ActionsColumn, SortByDirection } from '@patternfly/react-table';
import type { IAction } from '@patternfly/react-table';
import { ChatAIActions } from 'actions/ChatAIActions';
import { HistoryManager, URLParam } from 'app/History';
import { DefaultSecondaryMasthead } from 'components/DefaultSecondaryMasthead/DefaultSecondaryMasthead';
import { getFiltersFromURL, runFilters } from 'components/FilterList/FilterHelper';
import { StatefulFilters } from 'components/Filters/StatefulFilters';
import { RenderContent } from 'components/Nav/Page';
import { Refresh } from 'components/Refresh/Refresh';
import { VirtualList } from 'components/VirtualList/VirtualList';
import { RefreshIntervalManual } from 'config/Config';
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
  partitionTroubleshootingProblems
} from './partitionTroubleshooting';
import { TroubleshootingFixAction } from './TroubleshootingFixAction';
import { TroubleshootingHideRulesModal } from './TroubleshootingHideRulesModal';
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
    '& th .pf-v6-c-table__sort-indicator': { marginInlineStart: PFSpacer.xs }
  }
});

const toolbarControlsStyle = kialiStyle({
  alignItems: 'center',
  display: 'flex',
  flexWrap: 'wrap',
  gap: PFSpacer.sm
});

const activeHideRulesBarStyle = kialiStyle({
  alignItems: 'center',
  display: 'flex',
  flexWrap: 'wrap',
  gap: PFSpacer.sm,
  marginBottom: PFSpacer.sm,
  paddingLeft: PFSpacer.md,
  paddingRight: PFSpacer.md
});

export const TroubleshootingListPage: React.FC = () => {
  const { t } = useKialiTranslation();
  const dispatch = useKialiDispatch();
  const { search } = useLocation();
  const loaded = useManualRefreshState();
  const { lastRefreshAt, refreshInterval } = useRefreshInterval();
  const { error, hideRules, loaded: scanLoaded, problems } = useKialiSelector(state => state.ai.troubleshooting);
  const [isHideModalOpen, setIsHideModalOpen] = React.useState(false);

  const filters = React.useMemo(() => troubleshootingListFilters(t), [t]);
  const activeFilters = React.useMemo(() => getFiltersFromURL(filters, new URLSearchParams(search)), [filters, search]);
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

  const problemTitleById = React.useMemo(() => {
    const map = new Map<string, string>();
    problems.forEach(p => map.set(p.id, p.title || p.problem));
    return map;
  }, [problems]);

  const actions = rows.map(({ problem, rowKey, target }) => {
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
          <StatefulFilters initialFilters={filters} urlFilters={activeFilters}>
            <div className={toolbarControlsStyle} data-test="ai-troubleshooting-toolbar-controls">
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
              <Button
                data-test="troubleshooting-manage-hidden"
                icon={<EyeSlashIcon />}
                onClick={() => setIsHideModalOpen(true)}
                variant="secondary"
              >
                {activeHideRuleCount > 0
                  ? t('Hide rules ({{count}})', { count: activeHideRuleCount })
                  : t('Hide rules')}
              </Button>
            </div>
          </StatefulFilters>
        </VirtualList>
        {activeHideRuleCount > 0 && (
          <div className={activeHideRulesBarStyle} data-test="troubleshooting-active-hide-rules">
            {hideRules.namespaces.length > 0 && (
              <LabelGroup categoryName={t('Hidden namespaces')}>
                {hideRules.namespaces.map(ns => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide namespace {{ns}}', { ns }) }}
                    key={`bar-ns-${ns}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingNamespace(ns))}
                  >
                    {ns}
                  </Label>
                ))}
              </LabelGroup>
            )}
            {hideRules.resourceTypes.length > 0 && (
              <LabelGroup categoryName={t('Hidden types')}>
                {hideRules.resourceTypes.map(typeKey => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide resource type {{type}}', { type: typeKey }) }}
                    key={`bar-type-${typeKey}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingResourceType(typeKey))}
                  >
                    {getResourceTypeDisplayLabel(typeKey, t)}
                  </Label>
                ))}
              </LabelGroup>
            )}
            {hideRules.ruleIds.length > 0 && (
              <LabelGroup categoryName={t('Hidden rules')}>
                {hideRules.ruleIds.map(ruleId => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide rule {{ruleId}}', { ruleId }) }}
                    key={`bar-rule-${ruleId}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingRule(ruleId))}
                  >
                    {getRuleDisplayLabel(ruleId, t)}
                  </Label>
                ))}
              </LabelGroup>
            )}
            {hideRules.problemIds.length > 0 && (
              <LabelGroup categoryName={t('Hidden problems')}>
                {hideRules.problemIds.map(id => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide problem {{id}}', { id }) }}
                    key={`bar-prob-${id}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingProblem(id))}
                  >
                    {problemTitleById.get(id) ?? id}
                  </Label>
                ))}
              </LabelGroup>
            )}
            <Button
              data-test="troubleshooting-bar-clear-hide-rules"
              isInline
              onClick={() => dispatch(ChatAIActions.clearTroubleshootingHideRules())}
              variant="link"
            >
              {t('Clear all')}
            </Button>
          </div>
        )}
      </RenderContent>
      <TroubleshootingHideRulesModal
        hideRules={hideRules}
        isOpen={isHideModalOpen}
        onClose={() => setIsHideModalOpen(false)}
        problems={problems}
      />
    </div>
  );
};
