import { homeCluster } from 'config/ServerConfig';
import type { KialiAppState } from 'store/Store';
import type { Runtime } from 'types/Workload';

/** Cluster AI Usage metrics feature is on (tab can appear on the Kiali workload). */
export const showAIUsageDashboardTab = (aiConfig: KialiAppState['ai']): boolean => {
  return !!(aiConfig.enabled && aiConfig.consumption?.enabled);
};

/** Current user may open/use the AI Usage view. */
export const isAIUsageDashboardAllowed = (aiConfig: KialiAppState['ai']): boolean => {
  return !!aiConfig.consumption?.allowed;
};

type KialiWorkloadIdentity = {
  cluster?: string;
  labels?: { [key: string]: string };
  name?: string;
  namespace?: string;
  runtimes?: Runtime[];
};

const hasKialiInternalMetricsDashboard = (runtimes: Runtime[] | undefined): boolean =>
  !!runtimes?.some(runtime => runtime.dashboardRefs?.some(dashboard => dashboard.template === 'kiali'));

/**
 * True when the workload is the Kiali server (same place "Kiali Internal Metrics" appears
 * when custom dashboards are enabled).
 *
 * Frontend-only: does not require custom dashboards. Uses name/labels, and still accepts the
 * kiali dashboard template when present.
 */
export const isKialiServerWorkload = (workload: KialiWorkloadIdentity | undefined | null): boolean => {
  if (!workload?.name) {
    return false;
  }

  if (homeCluster?.name && workload.cluster && workload.cluster !== homeCluster.name) {
    return false;
  }

  if (hasKialiInternalMetricsDashboard(workload.runtimes)) {
    return true;
  }

  const labels = workload.labels ?? {};
  const appName = labels['app.kubernetes.io/name'] || labels.app || '';
  return workload.name === 'kiali' || appName === 'kiali';
};
