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
import { PFFontSize, PFFontWeight } from 'styles/PfTypography';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { t, t as translate } from 'utils/I18nUtils';
import { getNamespaceDetailUrl } from 'utils/NamespaceUtils';
import type { ParsedTroubleshootingTarget } from './partitionTroubleshooting';
import {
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

const problemRowStyle = kialiStyle({
  alignItems: 'center',
  display: 'inline-flex',
  gap: PFSpacer.xs
});

const detailsIconButtonStyle = kialiStyle({
  flexShrink: 0,
  paddingBlock: 0,
  paddingInline: PFSpacer.xs
});

const problemDetailsBodyStyle = kialiStyle({
  display: 'grid',
  fontSize: PFFontSize.default,
  gap: PFSpacer.md,
  overflowWrap: 'anywhere',
  $nest: {
    '& h3': { fontSize: PFFontSize.small, fontWeight: PFFontWeight.BodyBold, marginBlockEnd: PFSpacer.xs },
    '& ul': { listStyleType: 'disc', paddingInlineStart: PFSpacer.md },
    '& li + li': { marginBlockStart: PFSpacer.sm }
  }
});

const problemDetailsMetadataStyle = kialiStyle({
  color: 'var(--pf-t--global--text--color--subtle)',
  fontSize: PFFontSize.small,
  overflowWrap: 'anywhere'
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

const FindingDetailsBody = ({ problem }: { problem: TroubleshootingProblem }): React.JSX.Element => {
  const impact = isRedundantProblemImpact(problem) ? undefined : problem.impact;
  const checks = problem.checks ?? [];

  return (
    <div className={problemDetailsBodyStyle}>
      <p>{problem.problem}</p>
      {impact && (
        <div>
          <h3>{t('Impact')}</h3>
          <p>{impact}</p>
        </div>
      )}
      {checks.length > 0 && (
        <div>
          <h3>{t('Validation checks')}</h3>
          <ul>
            {checks.map(check => (
              <li data-test="ai-troubleshooting-check" key={`${check.code}-${check.path ?? ''}-${check.message}`}>
                <p>{check.message}</p>
                <p className={problemDetailsMetadataStyle}>
                  <code>{check.code}</code>
                  {check.path && (
                    <>
                      {' · '}
                      <code>{check.path}</code>
                    </>
                  )}
                </p>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
};

const FindingDetailsRule = ({ ruleId }: { ruleId: string }): React.JSX.Element => (
  <p className={problemDetailsMetadataStyle}>
    <strong>{t('Rule')}</strong> {getRuleDisplayLabel(ruleId)}
  </p>
);

const FindingDetails = ({ problem }: { problem: TroubleshootingProblem }): React.JSX.Element => {
  const detailsLabel = t('Problem details');

  return (
    <Popover
      aria-label={detailsLabel}
      bodyContent={<FindingDetailsBody problem={problem} />}
      closeBtnAriaLabel={t('Close')}
      footerContent={problem.ruleId ? <FindingDetailsRule ruleId={problem.ruleId} /> : undefined}
      hasAutoWidth
      headerComponent="h2"
      headerContent={detailsLabel}
      maxWidth="min(32rem, calc(100vw - 2rem))"
    >
      <Button
        aria-label={detailsLabel}
        className={detailsIconButtonStyle}
        data-test="troubleshooting-list-details"
        icon={<KialiIcon.Info />}
        variant="plain"
      />
    </Popover>
  );
};

const renderSeverity = (item: TroubleshootingListItem): React.JSX.Element => {
  const severity = item.problem.severity;
  const label = troubleshootingSeverityLabels()[severity ?? ''] ?? severity ?? t('Unknown');

  return (
    <Td dataLabel={t('Severity')} key={`VirtualItem_Severity_${item.rowKey}`} style={{ verticalAlign: 'middle' }}>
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
      <Td dataLabel={t('Category')} key={`VirtualItem_Category_${item.rowKey}`} style={{ verticalAlign: 'middle' }}>
        {troubleshootingCategoryLabels()[item.problem.category] ?? item.problem.category}
      </Td>
    ),
    sortable: true,
    title: 'Category',
    width: 10
  },
  {
    name: 'Cluster',
    param: 'cl',
    renderer: (item: TroubleshootingListItem): React.JSX.Element => {
      const cluster = item.problem.cluster || homeCluster?.name;
      return (
        <Td dataLabel={t('Cluster')} key={`VirtualItem_Cluster_${item.rowKey}`} style={{ verticalAlign: 'middle' }}>
          {cluster ? (
            <span className={resourceStyle}>
              <PFBadge badge={PFBadges.Cluster} size="sm" />
              {cluster}
            </span>
          ) : (
            '—'
          )}
        </Td>
      );
    },
    sortable: true,
    title: 'Cluster',
    width: 10
  },
  {
    name: 'Namespace',
    param: 'ns',
    renderer: (item: TroubleshootingListItem): React.JSX.Element => {
      const namespace = item.problem.namespace || item.target.namespace;
      const cluster = item.problem.cluster || homeCluster?.name;
      return (
        <Td dataLabel={t('Namespace')} key={`VirtualItem_Namespace_${item.rowKey}`} style={{ verticalAlign: 'middle' }}>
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
      <Td dataLabel={t('Resource')} key={`VirtualItem_Resource_${item.rowKey}`} style={{ verticalAlign: 'middle' }}>
        <FindingResource item={item} />
      </Td>
    ),
    sortable: true,
    title: 'Resource'
  },
  {
    name: 'Problem',
    param: 'problem',
    renderer: (item: TroubleshootingListItem): React.JSX.Element => {
      const { problem } = item;
      const headline = truncateLongHashes(problem.title || problem.problem);
      return (
        <Td
          className={problemCellStyle}
          dataLabel={t('Problem')}
          key={`VirtualItem_Problem_${item.rowKey}`}
          style={{ verticalAlign: 'middle' }}
        >
          <div className={problemRowStyle}>
            <span>{headline}</span>
            <FindingDetails problem={problem} />
          </div>
        </Td>
      );
    },
    sortable: true,
    title: 'Problem',
    width: 40
  }
];

export const troubleshootingListResource: Resource = { columns, name: 'troubleshooting' };
