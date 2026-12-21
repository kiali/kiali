import type { APIRequestContext } from '@playwright/test';
import { test } from '@playwright/test';
import { kialiUrl } from './kialiUrl';

type IstioComponentStatus = {
  cluster?: string;
  name: string;
  status: string;
};

const sleep = (ms: number): Promise<void> => new Promise(resolve => setTimeout(resolve, ms));

const isHealthyStatus = (status: string): boolean => status === 'Healthy';

/** Skip when the cluster reports non-healthy Istio components (local clusters often show warnings). */
export const skipUnlessHealthyIstioComponents = async (request: APIRequestContext): Promise<void> => {
  const response = await request.get(kialiUrl('/api/istio/status'));
  if (!response.ok()) {
    return;
  }
  const components = (await response.json()) as IstioComponentStatus[];
  const unhealthy = components.filter(component => component.status !== 'Healthy');
  if (unhealthy.length > 0) {
    test.skip(true, `Istio components are not all Healthy (${unhealthy.map(c => `${c.name}=${c.status}`).join(', ')})`);
  }
};

/**
 * After scaling istiod down on a cluster, Kiali may lag before the Clusters card shows issues.
 * Poll /api/istio/status until the named component is non-healthy on that cluster.
 */
export const waitForIstioComponentUnhealthy = async (
  request: APIRequestContext,
  cluster: string,
  componentName: string,
  timeoutMs = 120_000
): Promise<void> => {
  const deadline = Date.now() + timeoutMs;
  let lastSummary = '';

  while (Date.now() < deadline) {
    const response = await request.get(kialiUrl('/api/istio/status'));
    if (response.ok()) {
      const components = (await response.json()) as IstioComponentStatus[];
      const onCluster = components.filter(c => c.cluster === cluster && c.name === componentName);
      if (onCluster.length === 0) {
        lastSummary = `no ${componentName} row for cluster ${cluster}`;
      } else {
        const unhealthy = onCluster.filter(c => !isHealthyStatus(c.status));
        if (unhealthy.length > 0) {
          return;
        }
        lastSummary = onCluster.map(c => `${c.name}=${c.status}`).join(', ');
      }
    } else {
      lastSummary = `HTTP ${response.status()}`;
    }
    await sleep(5_000);
  }

  throw new Error(
    `Timed out waiting for unhealthy ${componentName} on cluster ${cluster} (${lastSummary || 'no data'})`
  );
};
