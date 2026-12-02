import { homeCluster } from 'config/ServerConfig';
import { isAIUsageDashboardAllowed, isKialiServerWorkload, showAIUsageDashboardTab } from '../aiUsageDashboardAccess';

describe('aiUsageDashboardAccess', () => {
  it('shows the tab when AI and consumption metrics are enabled', () => {
    expect(
      showAIUsageDashboardTab({
        enabled: true,
        consumption: { allowed: false, enabled: true }
      } as any)
    ).toBe(true);
  });

  it('hides the tab when AI master switch or consumption metrics are off', () => {
    expect(
      showAIUsageDashboardTab({
        enabled: false,
        consumption: { allowed: true, enabled: true }
      } as any)
    ).toBe(false);
    expect(
      showAIUsageDashboardTab({
        enabled: true,
        consumption: { allowed: true, enabled: false }
      } as any)
    ).toBe(false);
  });

  it('allows access only when consumption.allowed is true', () => {
    expect(
      isAIUsageDashboardAllowed({
        enabled: true,
        consumption: { allowed: true, enabled: true }
      } as any)
    ).toBe(true);
    expect(
      isAIUsageDashboardAllowed({
        enabled: true,
        consumption: { allowed: false, enabled: true }
      } as any)
    ).toBe(false);
  });
});

describe('isKialiServerWorkload', () => {
  it('matches the default kiali workload by name without dashboards', () => {
    expect(isKialiServerWorkload({ name: 'kiali', namespace: 'istio-system', runtimes: [] })).toBe(true);
  });

  it('matches via app.kubernetes.io/name when deployment name differs', () => {
    expect(
      isKialiServerWorkload({
        labels: { 'app.kubernetes.io/name': 'kiali' },
        name: 'kiali-ossm',
        namespace: 'istio-system',
        runtimes: []
      })
    ).toBe(true);
  });

  it('matches via the Kiali Internal Metrics dashboard template when present', () => {
    expect(
      isKialiServerWorkload({
        name: 'custom-name',
        namespace: 'custom-ns',
        runtimes: [{ name: 'Kiali', dashboardRefs: [{ template: 'kiali', title: 'Kiali Internal Metrics' }] }]
      })
    ).toBe(true);
  });

  it('rejects unrelated workloads', () => {
    expect(
      isKialiServerWorkload({
        labels: { app: 'prometheus' },
        name: 'prometheus',
        namespace: 'istio-system',
        runtimes: []
      })
    ).toBe(false);
  });

  it('rejects the Kiali workload on a non-home cluster when home cluster is known', () => {
    if (!homeCluster?.name) {
      return;
    }
    expect(
      isKialiServerWorkload({
        cluster: `${homeCluster.name}-remote`,
        name: 'kiali',
        namespace: 'istio-system',
        runtimes: []
      })
    ).toBe(false);
  });
});
