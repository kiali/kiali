import type { ProxyVersionComparison } from '../types/IstioObjects';
import { t } from './I18nUtils';

// The comparison itself is computed by the backend, so Workload Details and Troubleshooting agree.
// These helpers only turn it into text.

export const isProxyVersionSkewed = (comparison?: ProxyVersionComparison): boolean => comparison?.state === 'skew';

export const proxyVersionReasonText = (reason?: string): string => {
  switch (reason) {
    case 'conflicting_istiod_reports':
      return t('Kiali received conflicting version reports from Istiod for this pod');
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
