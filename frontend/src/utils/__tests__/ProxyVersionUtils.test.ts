import { controlPlaneVersionText, isProxyVersionSkewed, proxyVersionComparisonText } from '../ProxyVersionUtils';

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

  it('describes each comparison state', () => {
    expect(proxyVersionComparisonText({ state: 'match' })).toBe('Match');
    expect(proxyVersionComparisonText({ state: 'skew' })).toBe('Version skew');
    expect(proxyVersionComparisonText({ state: 'unknown', reason: 'istio_api_disabled' })).toBe(
      'Unknown (Istio API is disabled)'
    );
    expect(proxyVersionComparisonText({ state: 'unknown' })).toBe('Unknown');
  });

  it('shows the control plane version with its revision, or Unknown', () => {
    expect(
      controlPlaneVersionText({ state: 'match', controlPlaneVersion: '1.28.0', controlPlaneRevision: 'canary' })
    ).toBe('1.28.0 (revision canary)');
    expect(controlPlaneVersionText({ state: 'unknown' })).toBe('Unknown');
  });
});
