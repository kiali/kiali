import type { APIRequestContext } from '@playwright/test';
import { expect, test } from '@playwright/test';
import { kubectlExec } from './kubectl';
import { kialiUrl } from './kialiUrl';

type KialiConfig = {
  ambientEnabled?: boolean;
  gatewayAPIEnabled?: boolean;
  kialiFeatureFlags?: {
    istioInjectionAction?: boolean;
    istioUpgradeAction?: boolean;
  };
};

type ServiceListItem = {
  additionalDetailSample?: { icon?: string } | null;
  name: string;
};

export async function getKialiConfig(request: APIRequestContext): Promise<KialiConfig> {
  // /api/config can stall for minutes when the Kiali server hangs (recurring on
  // QE clusters); without a per-attempt timeout the call burns the caller's
  // full test budget. Retry briefly so a short stall recovers transparently.
  let config: KialiConfig | undefined;
  await expect(async () => {
    const response = await request.get(kialiUrl('/api/config'), { timeout: 15_000 });
    expect(response.ok(), `GET /api/config responded ${response.status()}`).toBeTruthy();
    config = (await response.json()) as KialiConfig;
  }).toPass({ timeout: 45_000 });
  return config ?? {};
}

export async function isGatewayApiEnabled(request: APIRequestContext): Promise<boolean> {
  const config = await getKialiConfig(request);
  return Boolean(config.gatewayAPIEnabled);
}

export async function isIstioInjectionUiEnabled(request: APIRequestContext): Promise<boolean> {
  const config = await getKialiConfig(request);
  const flags = config.kialiFeatureFlags;
  return Boolean(flags?.istioInjectionAction) && !flags?.istioUpgradeAction;
}

export function hasGrafanaDeployment(): boolean {
  return kubectlExec('kubectl get deployment grafana -n istio-system').exitCode === 0;
}

/** Perses Helm chart exposes svc/perses in istio-system (workload is a StatefulSet, not a Deployment). */
export function hasPersesInCluster(): boolean {
  return kubectlExec('kubectl get svc perses -n istio-system').exitCode === 0;
}

/** True when Kiali has external_services.perses enabled (204 from /api/perses means disabled). */
export async function isPersesEnabledInKiali(request: APIRequestContext): Promise<boolean> {
  const response = await request.get(kialiUrl('/api/perses'));
  return response.ok() && response.status() !== 204;
}

export async function hasPersesExternalLinks(request: APIRequestContext): Promise<boolean> {
  const response = await request.get(kialiUrl('/api/perses'));
  if (!response.ok() || response.status() === 204) {
    return false;
  }
  const text = await response.text();
  if (!text.trim()) {
    return false;
  }
  try {
    const body = JSON.parse(text) as { externalLinks?: unknown[] };
    return (body.externalLinks?.length ?? 0) > 0;
  } catch {
    return false;
  }
}

export function hasSailIstioCr(): boolean {
  return kubectlExec('kubectl get istio default -n istio-system').exitCode === 0;
}

/** True when running under the OSSMC kiosk (PLAYWRIGHT_OSSMC=true). */
export const isOssmc = (): boolean => process.env.PLAYWRIGHT_OSSMC === 'true';

export function hasLoggersNamespace(): boolean {
  return kubectlExec('kubectl get namespace loggers').exitCode === 0;
}

/** Skip when Kiali is not configured with additional_display_details (operator/CI default). */
export const skipUnlessApiDocumentationConfigured = async (
  request: APIRequestContext,
  namespace: string,
  serviceName: string
): Promise<void> => {
  const response = await request.get(kialiUrl(`/api/clusters/services?namespaces=${namespace}&health=true`));
  if (!response.ok()) {
    test.skip(true, 'Could not fetch services list to verify API documentation config');
    return;
  }
  const body = (await response.json()) as { services?: ServiceListItem[] };
  const service = body.services?.find(item => item.name === serviceName);
  if (!service?.additionalDetailSample?.icon) {
    test.skip(
      true,
      'API Documentation requires additional_display_details in Kiali config (restart with hack/ci-yaml/ci-test-config-*.yaml)'
    );
  }
};
