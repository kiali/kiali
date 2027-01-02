import * as React from 'react';
import type { ObjectCheck, ProxyVersionComparison } from '../../types/IstioObjects';
import { ValidationTypes } from '../../types/IstioObjects';
import type { ProxyStatus, Status } from '../../types/Health';
import {
  DEGRADED,
  hasProxyStatusInfoSeverity,
  HEALTHY,
  INFO,
  isProxyStatusSynced,
  mergeStatus
} from '../../types/Health';
import { Tooltip, TooltipPosition } from '@patternfly/react-core';
import { ProxyStatusList } from './ProxyStatusList';
import { highestSeverity, validationToHealth } from '../../types/ServiceInfo';
import { ValidationStack } from '../../components/Validations/ValidationStack';
import { createIcon } from 'config/KialiIcon';
import { useKialiTranslation } from 'utils/I18nUtils';
import { controlPlaneVersionText, isProxyVersionSkewed } from 'utils/ProxyVersionUtils';
import { healthIndicatorStyle } from 'styles/HealthStyle';
import { PFSpacer } from 'styles/PfSpacer';
import { kialiStyle } from 'styles/StyleUtils';

type PodStatusProps = {
  checks?: ObjectCheck[];
  proxyStatus?: ProxyStatus;
  proxyVersion?: ProxyVersionComparison;
};

const tooltipSectionsStyle = kialiStyle({
  display: 'grid',
  gap: PFSpacer.sm
});

export const PodStatus: React.FC<PodStatusProps> = (props: PodStatusProps) => {
  const { t } = useKialiTranslation();
  const versionSkewed = isProxyVersionSkewed(props.proxyVersion);

  const syncSeverity: Status =
    props.proxyStatus && hasProxyStatusInfoSeverity(props.proxyStatus)
      ? INFO
      : props.proxyStatus && !isProxyStatusSynced(props.proxyStatus)
        ? DEGRADED
        : HEALTHY;

  // Only a comparable version skew is a warning; an unknown comparison is not.
  const proxyStatusSeverity: Status = versionSkewed ? mergeStatus(syncSeverity, DEGRADED) : syncSeverity;

  const showTooltip = (): boolean => {
    const validationSeverity: ValidationTypes = highestSeverity(props.checks || []);
    return proxyStatusSeverity.id !== HEALTHY.id || validationSeverity !== ValidationTypes.Correct;
  };

  if (showTooltip()) {
    const severityIcon = (): Status => {
      const validationSeverity: Status = validationToHealth(highestSeverity(props.checks ?? []));
      return mergeStatus(proxyStatusSeverity, validationSeverity);
    };

    const tooltipContent: React.ReactNode = (
      <div className={tooltipSectionsStyle}>
        <ProxyStatusList status={props.proxyStatus} />
        {versionSkewed && props.proxyVersion && (
          <div data-test="proxy-version-skew">
            <strong>{t('Proxy version skew')}</strong>
            <div>{t('Proxy {{version}}', { version: props.proxyVersion.proxyVersion })}</div>
            <div>{t('Control plane {{version}}', { version: controlPlaneVersionText(props.proxyVersion) })}</div>
          </div>
        )}
        <ValidationStack checks={props.checks} />
      </div>
    );

    return (
      <Tooltip
        aria-label={t('Pod Status')}
        className={healthIndicatorStyle}
        position={TooltipPosition.auto}
        enableFlip={true}
        content={tooltipContent}
      >
        <span data-test="proxy-status">{createIcon(severityIcon())}</span>
      </Tooltip>
    );
  } else {
    return createIcon(HEALTHY);
  }
};
