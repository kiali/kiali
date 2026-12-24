import * as React from 'react';
import type { ObjectValidation, Pod } from '../../types/IstioObjects';
import type { IRow, ISortBy } from '@patternfly/react-table';
import { SortByDirection, TableVariant } from '@patternfly/react-table';
import {
  Card,
  CardBody,
  CardHeader,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  Popover,
  PopoverPosition,
  Title,
  TitleSizes,
  Tooltip,
  TooltipPosition
} from '@patternfly/react-core';
import { PodStatus } from './PodStatus';
import { kialiStyle } from 'styles/StyleUtils';
import { KialiIcon } from '../../config/KialiIcon';
import { LocalTime } from '../../components/Time/LocalTime';
import { Labels } from '../../components/Label/Labels';
import { PFBadge, PFBadges } from '../../components/Pf/PfBadges';
import type { SortableTh } from 'components/Table/SimpleTable';
import { SimpleTable } from 'components/Table/SimpleTable';
import { infoStyle } from 'styles/IconStyle';
import { PFSpacer } from 'styles/PfSpacer';
import { INJECTION_LABEL_REV } from 'config/ServerConfig';
import { useKialiTranslation } from 'utils/I18nUtils';
import { controlPlaneVersionText, isProxyVersionSkewed, proxyVersionReasonText } from 'utils/ProxyVersionUtils';

type WorkloadPodsProps = {
  namespace: string;
  pods: Pod[];
  validations: { [key: string]: ObjectValidation };
  workload: string;
};

const emptyStyle = kialiStyle({
  padding: 0,
  margin: 0
});

const podPopoverStyle = kialiStyle({
  maxWidth: '25rem',
  $nest: {
    '& .pf-v6-c-description-list__group': {
      rowGap: 0
    },
    '& .pf-v6-c-description-list': {
      rowGap: '0.25rem'
    }
  }
});

const istioProxyName = 'istio-proxy';

const proxyImageStyle = kialiStyle({
  overflowWrap: 'anywhere'
});

const proxyVersionWarningStyle = kialiStyle({
  display: 'inline-flex',
  alignItems: 'center',
  gap: PFSpacer.xs,
  marginInlineStart: PFSpacer.sm
});

const fixedTableStyle = kialiStyle({
  tableLayout: 'fixed',
  width: '100%'
});

const nameCellStyle = kialiStyle({
  display: 'flex',
  alignItems: 'center',
  gap: '0.25rem',
  minWidth: 0
});

const podNameStyle = kialiStyle({
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
  minWidth: 0
});

export const WorkloadPods: React.FC<WorkloadPodsProps> = (props: WorkloadPodsProps) => {
  const { t } = useKialiTranslation();
  const [sortIndex, setSortIndex] = React.useState<number>(0);
  const [sortDirection, setSortDirection] = React.useState<SortByDirection>(SortByDirection.asc);

  const columns: SortableTh[] = [
    { title: t('Name'), width: 50, sortable: true },
    { title: t('Revision'), width: 30, sortable: true },
    { title: t('Health'), width: 20, sortable: true }
  ];

  const sort: ISortBy = { index: sortIndex, direction: sortDirection };
  const onSort = (_event: React.MouseEvent, index: number, direction: SortByDirection): void => {
    setSortIndex(index);
    setSortDirection(direction);
  };

  const noPods: React.ReactNode = (
    <EmptyState variant={EmptyStateVariant.sm} className={emptyStyle}>
      <EmptyStateBody className={emptyStyle}>No Pods in workload {props.workload}</EmptyStateBody>
    </EmptyState>
  );

  const sortedPods = [...props.pods].sort((a, b) => {
    const columnKeys = ['name', 'revision', 'status'];
    const key = columnKeys[sortIndex];

    const aValue = key === 'revision' ? (a.annotations?.[INJECTION_LABEL_REV] ?? '') : a[key];
    const bValue = key === 'revision' ? (b.annotations?.[INJECTION_LABEL_REV] ?? '') : b[key];

    if (aValue < bValue) return sortDirection === SortByDirection.asc ? -1 : 1;
    if (aValue > bValue) return sortDirection === SortByDirection.asc ? 1 : -1;
    return 0;
  });

  const rows: IRow[] = sortedPods.map((pod, _podIdx) => {
    const { proxyVersion } = pod;
    let validation: ObjectValidation = {} as ObjectValidation;

    if (props.validations[pod.name]) {
      validation = props.validations[pod.name];
    }

    const proxyImage =
      pod.istioContainers?.find(container => container.name === istioProxyName)?.image ||
      pod.istioInitContainers?.find(container => container.name === istioProxyName)?.image ||
      pod.containers?.find(container => container.name === istioProxyName)?.image;
    const istioInitImages = pod.istioInitContainers
      ?.filter(container => container.name !== istioProxyName)
      .map(container => container.image)
      .join(', ');
    const istioImages = pod.istioContainers
      ?.filter(container => container.name !== istioProxyName)
      .map(container => container.image)
      .join(', ');

    const comparisonUnavailableReason =
      proxyVersion?.state === 'unknown' ? proxyVersionReasonText(proxyVersion.reason) : '';

    const podProperties = (
      <DescriptionList isCompact>
        <DescriptionListGroup>
          <DescriptionListTerm>Created</DescriptionListTerm>
          <DescriptionListDescription>
            <LocalTime time={pod.createdAt} />
          </DescriptionListDescription>
        </DescriptionListGroup>

        <DescriptionListGroup>
          <DescriptionListTerm>Created By</DescriptionListTerm>
          <DescriptionListDescription>
            {pod.createdBy && pod.createdBy.length > 0
              ? pod.createdBy.map(ref => `${ref.name} (${ref.kind})`).join(', ')
              : 'Not found'}
          </DescriptionListDescription>
        </DescriptionListGroup>

        <DescriptionListGroup>
          <DescriptionListTerm>Service Account</DescriptionListTerm>
          <DescriptionListDescription>{pod.serviceAccountName ?? 'Not found'}</DescriptionListDescription>
        </DescriptionListGroup>

        {istioInitImages && (
          <DescriptionListGroup>
            <DescriptionListTerm>{t('Istio Init Container')}</DescriptionListTerm>
            <DescriptionListDescription>{istioInitImages}</DescriptionListDescription>
          </DescriptionListGroup>
        )}

        {istioImages && (
          <DescriptionListGroup>
            <DescriptionListTerm>{t('Istio Container')}</DescriptionListTerm>
            <DescriptionListDescription>{istioImages}</DescriptionListDescription>
          </DescriptionListGroup>
        )}

        {proxyVersion && (
          <>
            <DescriptionListGroup>
              <DescriptionListTerm>{t('Istio Control Plane Version')}</DescriptionListTerm>
              <DescriptionListDescription data-test="control-plane-version">
                {controlPlaneVersionText(proxyVersion)}
              </DescriptionListDescription>
            </DescriptionListGroup>

            <DescriptionListGroup>
              <DescriptionListTerm>{t('Istio Proxy Version')}</DescriptionListTerm>
              <DescriptionListDescription data-test="proxy-version">
                {proxyVersion.proxyVersion || t('Unknown')}
                {isProxyVersionSkewed(proxyVersion) && (
                  <span className={proxyVersionWarningStyle} data-test="proxy-version-skew-warning">
                    <span aria-hidden="true">
                      <KialiIcon.Warning />
                    </span>
                    {t('Version skew')}
                  </span>
                )}
                {comparisonUnavailableReason && <div>{comparisonUnavailableReason}</div>}
              </DescriptionListDescription>
            </DescriptionListGroup>
          </>
        )}

        {proxyImage && (
          <DescriptionListGroup>
            <DescriptionListTerm>{t('Istio Proxy Image')}</DescriptionListTerm>
            <DescriptionListDescription className={proxyImageStyle} data-test="proxy-image">
              {proxyImage}
            </DescriptionListDescription>
          </DescriptionListGroup>
        )}

        {pod.protocol && (
          <DescriptionListGroup>
            <DescriptionListTerm data-test="protocol">{t('Protocol')}</DescriptionListTerm>
            <DescriptionListDescription data-test="protocol-value">{pod.protocol}</DescriptionListDescription>
          </DescriptionListGroup>
        )}

        <DescriptionListGroup>
          <DescriptionListTerm>Labels</DescriptionListTerm>
          <DescriptionListDescription>
            <Labels labels={pod.labels} expanded={true} />
          </DescriptionListDescription>
        </DescriptionListGroup>
      </DescriptionList>
    );

    return {
      cells: [
        <span className={nameCellStyle}>
          <PFBadge badge={PFBadges.Pod} size="sm" position={TooltipPosition.top} />

          <Tooltip content={pod.name} position={TooltipPosition.top}>
            <span className={podNameStyle}>{pod.name}</span>
          </Tooltip>

          <Popover
            aria-label={t('Pod details')}
            className={podPopoverStyle}
            position={PopoverPosition.right}
            headerContent={
              <>
                <PFBadge badge={PFBadges.Pod} size="sm" /> {pod.name}
              </>
            }
            bodyContent={podProperties}
            showClose={true}
            triggerAction="click"
          >
            <span data-test="pod-info" style={{ cursor: 'pointer' }}>
              <KialiIcon.Info className={infoStyle} />
            </span>
          </Popover>
        </span>,

        <Tooltip content={pod.annotations?.[INJECTION_LABEL_REV] ?? 'N/A'} position={TooltipPosition.top}>
          <span className={podNameStyle}>{pod.annotations?.[INJECTION_LABEL_REV] ?? 'N/A'}</span>
        </Tooltip>,

        <PodStatus proxyStatus={pod.proxyStatus} proxyVersion={proxyVersion} checks={validation.checks} />
      ]
    };
  });

  return (
    <Card isCompact={true} id="WorkloadPodsCard">
      <CardHeader>
        <Title headingLevel="h4" size={TitleSizes.md}>
          Pods
        </Title>
      </CardHeader>

      <CardBody>
        <SimpleTable
          className={fixedTableStyle}
          label={t('Workload Pod List')}
          columns={columns}
          rows={rows}
          variant={TableVariant.compact}
          emptyState={noPods}
          sortBy={sort}
          onSort={onSort}
        />
      </CardBody>
    </Card>
  );
};
