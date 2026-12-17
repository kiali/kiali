import * as React from 'react';
import type { ObjectCheck} from '../../types/IstioObjects';
import { ValidationTypes } from '../../types/IstioObjects';
import type {
  ProxyStatus,
  Status
} from '../../types/Health';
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
import type { ProxyVersionComparison } from '../../types/IstioObjects';
import { controlPlaneVersionText, isProxyVersionSkewed } from 'utils/ProxyVersionUtils';
import { kialiStyle } from 'styles/StyleUtils';

type PodStatusProps = {
  checks?: ObjectCheck[];
  proxyStatus?: ProxyStatus;
  proxyVersion?: ProxyVersionComparison;
};

// Matches the title of the Istio Proxy Status section in the same tooltip
const versionSkewTitleStyle = kialiStyle({
  fontSize: '1.1rem',
  fontWeight: 'bold'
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
      <>
        <ProxyStatusList status={props.proxyStatus} />
        {versionSkewed && props.proxyVersion && (
          <div data-test="proxy-version-skew">
            <div className={versionSkewTitleStyle}>{t('Istio Proxy Version')}</div>
            <div>
              {t('Version skew: proxy {{proxyVersion}}, control plane {{controlPlaneVersion}}', {
                proxyVersion: props.proxyVersion.proxyVersion,
                controlPlaneVersion: controlPlaneVersionText(props.proxyVersion)
              })}
            </div>
          </div>
        )}
        <ValidationStack checks={props.checks} />
      </>
    );

    return (
      <Tooltip aria-label={t('Pod Status')} position={TooltipPosition.auto} enableFlip={true} content={tooltipContent}>
        <span data-test="proxy-status">{createIcon(severityIcon())}</span>
      </Tooltip>
    );
  } else {
    return createIcon(HEALTHY);
  }
};
