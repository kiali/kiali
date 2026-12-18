import type { ProxyVersionComparison } from '../types/IstioObjects';
import { t } from './I18nUtils';

// The comparison itself is computed by the backend, so Workload Details and Troubleshooting agree.
// These helpers only turn it into text.

export const isProxyVersionSkewed = (comparison?: ProxyVersionComparison): boolean => comparison?.state === 'skew';

export const proxyVersionReasonText = (reason?: string): string => {
  switch (reason) {
    case 'istio_api_disabled':
      return t('Istio API is disabled');
    case 'proxy_not_connected':
      return t('Proxy status not reported by istiod');
    case 'proxy_version_unavailable':
      return t('Proxy did not report a version');
    case 'control_plane_version_unavailable':
      return t('Control plane version is not known');
    case 'versions_not_comparable':
      return t('Versions are not comparable');
    default:
      return '';
  }
};

export const proxyVersionComparisonText = (comparison: ProxyVersionComparison): string => {
  switch (comparison.state) {
    case 'match':
      return t('Match');
    case 'skew':
      return t('Version skew');
    default: {
      const reason = proxyVersionReasonText(comparison.reason);
      return reason ? t('Unknown ({{reason}})', { reason: reason }) : t('Unknown');
    }
  }
};

export const controlPlaneVersionText = (comparison: ProxyVersionComparison): string => {
  if (!comparison.controlPlaneVersion) {
    return t('Unknown');
  }
  return comparison.controlPlaneRevision
    ? t('{{version}} (revision {{revision}})', {
        version: comparison.controlPlaneVersion,
        revision: comparison.controlPlaneRevision
      })
    : comparison.controlPlaneVersion;
};
