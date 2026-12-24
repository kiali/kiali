import { fireEvent, render, screen } from '@testing-library/react';
import { PodStatus } from '../PodStatus';
import type { ProxyStatus } from '../../../types/Health';
import type { ProxyVersionComparison } from '../../../types/IstioObjects';

rstest.mock('utils/I18nUtils', () => {
  const interpolate = (key: string, options?: Record<string, string>): string =>
    key.replace(/\{\{(\w+)\}\}/g, (_match, name: string) => options?.[name] ?? '');

  return {
    useKialiTranslation: () => ({ t: interpolate }),
    t: interpolate
  };
});

const syncedProxyStatus: ProxyStatus = {
  CDS: 'Synced',
  EDS: 'Synced',
  LDS: 'Synced',
  RDS: 'Synced'
};

describe('PodStatus', () => {
  it('shows no warning when the proxy and control plane versions match', () => {
    const proxyVersion: ProxyVersionComparison = {
      state: 'match',
      proxyVersion: '1.28.0',
      controlPlaneVersion: '1.28.0'
    };
    const { container } = render(<PodStatus proxyStatus={syncedProxyStatus} proxyVersion={proxyVersion} />);

    expect(container.querySelector('[data-test="proxy-status"]')).toBeNull();
  });

  it('shows no warning when the comparison is unknown', () => {
    const proxyVersion: ProxyVersionComparison = {
      state: 'unknown',
      reason: 'control_plane_version_unavailable',
      proxyVersion: '1.27.3'
    };
    const { container } = render(<PodStatus proxyStatus={syncedProxyStatus} proxyVersion={proxyVersion} />);

    expect(container.querySelector('[data-test="proxy-status"]')).toBeNull();
  });

  it('warns on version skew and names both versions', async () => {
    const proxyVersion: ProxyVersionComparison = {
      state: 'skew',
      proxyVersion: '1.27.3',
      controlPlaneVersion: '1.28.0',
      controlPlaneRevision: 'default'
    };
    const { container } = render(<PodStatus proxyStatus={syncedProxyStatus} proxyVersion={proxyVersion} />);

    const trigger = container.querySelector('[data-test="proxy-status"]');
    expect(trigger).not.toBeNull();

    fireEvent.mouseEnter(trigger!);

    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent('Proxy version skew');
    expect(screen.getByText('Proxy 1.27.3')).toBeInTheDocument();
    expect(screen.getByText('Control plane 1.28.0 (revision default)')).toBeInTheDocument();
  });
});
