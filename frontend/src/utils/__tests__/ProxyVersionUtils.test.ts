import { controlPlaneVersionText, isProxyVersionSkewed, proxyVersionReasonText } from '../ProxyVersionUtils';

rstest.mock('utils/I18nUtils', () => {
  const interpolate = (key: string, options?: Record<string, string>): string =>
    key.replace(/\{\{(\w+)\}\}/g, (_match, name: string) => options?.[name] ?? '');

  return { t: interpolate };
});

describe('ProxyVersionUtils', () => {
  it('treats only the skew state as skewed', () => {
    expect(isProxyVersionSkewed({ state: 'skew' })).toBe(true);
    expect(isProxyVersionSkewed({ state: 'match' })).toBe(false);
    expect(isProxyVersionSkewed({ state: 'unknown' })).toBe(false);
    expect(isProxyVersionSkewed(undefined)).toBe(false);
  });

  it('describes why the comparison is unavailable', () => {
    expect(proxyVersionReasonText('conflicting_istiod_reports')).toBe(
      'Kiali received conflicting version reports from Istiod for this pod'
    );
    expect(proxyVersionReasonText('istio_api_disabled')).toBe('Istio API is disabled');
    expect(proxyVersionReasonText('control_plane_version_unavailable')).toBe('Control plane version is not known');
    expect(proxyVersionReasonText(undefined)).toBe('');
  });

  it('shows the control plane version with its revision, or Unknown', () => {
    expect(
      controlPlaneVersionText({ state: 'match', controlPlaneVersion: '1.28.0', controlPlaneRevision: 'canary' })
    ).toBe('1.28.0 (revision canary)');
    expect(controlPlaneVersionText({ state: 'unknown' })).toBe('Unknown');
  });
});
