import * as React from 'react';
import { Button, Popover } from '@patternfly/react-core';
import { Td } from '@patternfly/react-table';
import { KialiLink } from 'components/Link/KialiLink';
import { PFBadge, PFBadges } from 'components/Pf/PfBadges';
import type { Resource, ResourceType } from 'components/VirtualList/Config';
import { KialiIcon } from 'config/KialiIcon';
import { homeCluster } from 'config/ServerConfig';
import { useKialiSelector } from 'hooks/redux';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import { PFFontSize } from 'styles/PfTypography';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { t, t as translate } from 'utils/I18nUtils';
import { getNamespaceDetailUrl } from 'utils/NamespaceUtils';
import type { ParsedTroubleshootingTarget } from './partitionTroubleshooting';
import {
  cleanProblemText,
  getRuleDisplayLabel,
  isRedundantProblemImpact,
  parseTroubleshootingTarget,
  truncateLongHashes
} from './partitionTroubleshooting';
import { getTroubleshootingResourceLink } from './troubleshootingResourceLink';
import { TroubleshootingLink } from './TroubleshootingLink';

export type TroubleshootingListItem = {
  name: string;
  problem: TroubleshootingProblem;
  rowKey: string;
  target: ParsedTroubleshootingTarget;
};

export const toTroubleshootingListItems = (problems: TroubleshootingProblem[]): TroubleshootingListItem[] =>
  problems.map(problem => {
    const target = parseTroubleshootingTarget(problem);
    return {
      name: target.name || problem.target,
      problem,
      rowKey: `troubleshooting-${problem.id}`,
      target
    };
  });

export const troubleshootingCategoryLabels = (
  translateFn: (key: string) => string = translate
): Record<string, string> => ({
  connectivity: translateFn('Connectivity'),
  control_plane: translateFn('Control plane'),
  data_plane: translateFn('Data plane'),
  istio_objects: translateFn('Istio Objects'),
  observability_stack: translateFn('Observability'),
  security: translateFn('Security'),
  traffic: translateFn('Traffic')
});

export const troubleshootingSeverityLabels = (
  translateFn: (key: string) => string = translate
): Record<string, string> => ({
  critical: translateFn('Critical'),
  warning: translateFn('Warning')
});

const problemCellStyle = kialiStyle({
  $nest: {
    '&&': { whiteSpace: 'normal', minWidth: '14rem' }
  }
});

const problemSummaryStyle = kialiStyle({
  color: 'var(--pf-t--global--text--color--subtle)',
  fontSize: PFFontSize.small
});

const resourceStyle = kialiStyle({ display: 'flex', alignItems: 'center', gap: PFSpacer.xs });

const FindingResource = ({ item }: { item: TroubleshootingListItem }): React.JSX.Element => {
  const duration = useKialiSelector(state => state.userSettings.duration);
  const refresh = useKialiSelector(state => state.userSettings.refreshInterval);
  const { problem, target } = item;
  const link = getTroubleshootingResourceLink(problem, target, { duration, refresh });
  const badge = target.badgeKey ? PFBadges[target.badgeKey] : undefined;

  return (
    <span className={resourceStyle}>
      {badge && <PFBadge badge={badge} size="sm" />}
      {link ? (
        <TroubleshootingLink dataTest={link.dataTest} to={link.to}>
          {item.name || link.label}
        </TroubleshootingLink>
      ) : (
        item.name || '—'
      )}
    </span>
  );
};

const FindingDetails = ({ problem }: { problem: TroubleshootingProblem }): React.JSX.Element => {
  const impact = isRedundantProblemImpact(problem) ? undefined : problem.impact;
  const checks = problem.checks ?? [];

  return (
    <Popover
      aria-label={t('Finding details')}
      bodyContent={
        <div>
          <p>{problem.problem}</p>
          {impact && <p>{impact}</p>}
          {checks.length > 0 && (
            <ul>
              {checks.map(check => (
                <li data-test="ai-troubleshooting-check" key={`${check.code}-${check.path ?? ''}-${check.message}`}>
                  {`[${check.code}] ${check.message}${check.path ? ` (${check.path})` : ''}`}
                </li>
              ))}
            </ul>
          )}
          {problem.ruleId && (
            <p className={problemSummaryStyle}>{`${t('Rule')}: ${getRuleDisplayLabel(problem.ruleId)}`}</p>
          )}
        </div>
      }
      headerContent={t('Finding details')}
    >
      <Button data-test="troubleshooting-list-details" isInline variant="link">
        {t('Details')}
      </Button>
    </Popover>
  );
};

const renderSeverity = (item: TroubleshootingListItem): React.JSX.Element => {
  const severity = item.problem.severity;
  const label = troubleshootingSeverityLabels()[severity ?? ''] ?? severity ?? t('Unknown');

  return (
    <Td dataLabel={t('Severity')}>
      <span className={resourceStyle}>
        {severity === 'critical' && <KialiIcon.ExclamationCircle status="danger" />}
        {severity === 'warning' && <KialiIcon.ExclamationTriangle status="warning" />}
        {label}
      </span>
    </Td>
  );
};

const columns: ResourceType<TroubleshootingListItem>[] = [
  {
    name: 'Severity',
    param: 'severity',
    renderer: renderSeverity,
    sortable: true,
    title: 'Severity',
    width: 10
  },
  {
    name: 'Category',
    param: 'category',
    renderer: (item: TroubleshootingListItem): React.JSX.Element => (
      <Td dataLabel={t('Category')}>
        {troubleshootingCategoryLabels()[item.problem.category] ?? item.problem.category}
      </Td>
    ),
    sortable: true,
    title: 'Category',
    width: 10
  },
  {
    name: 'Namespace',
    param: 'ns',
    renderer: (item: TroubleshootingListItem): React.JSX.Element => {
      const namespace = item.problem.namespace || item.target.namespace;
      const cluster = item.problem.cluster || homeCluster?.name;
      return (
        <Td dataLabel={t('Namespace')}>
          {namespace ? (
            <KialiLink
              dataTest="troubleshooting-list-namespace-link"
              to={getNamespaceDetailUrl({ cluster, name: namespace })}
            >
              {namespace}
            </KialiLink>
          ) : (
            '—'
          )}
        </Td>
      );
    },
    sortable: true,
    title: 'Namespace',
    width: 15
  },
  {
    name: 'Resource',
    param: 'resource',
    renderer: (item: TroubleshootingListItem): React.JSX.Element => (
      <Td dataLabel={t('Resource')}>
        <FindingResource item={item} />
      </Td>
    ),
    sortable: true,
    title: 'Resource'
  },
  {
    name: 'Problem',
    param: 'problem',
    renderer: ({ problem, target }: TroubleshootingListItem): React.JSX.Element => {
      const headline = truncateLongHashes(problem.title || problem.problem);
      const summary = cleanProblemText(problem, target);
      const showSummary = Boolean(summary && summary !== headline);
      return (
        <Td className={problemCellStyle} dataLabel={t('Problem')}>
          <strong>{headline}</strong>
          {showSummary && <div className={problemSummaryStyle}>{summary}</div>}
          <div>
            <FindingDetails problem={problem} />
          </div>
        </Td>
      );
    },
    sortable: true,
    title: 'Problem',
    width: 45
  }
];

export const troubleshootingListResource: Resource = { columns, name: 'troubleshooting' };
