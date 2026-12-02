import type { KialiAppState } from 'store/Store';

/** Cluster AI Usage metrics feature is on (tab can appear on the Kiali workload). */
export const showAIUsageDashboardTab = (aiConfig: KialiAppState['ai']): boolean => {
  return !!(aiConfig.enabled && aiConfig.consumption?.enabled);
};

/** Current user may open/use the AI Usage view. */
export const isAIUsageDashboardAllowed = (aiConfig: KialiAppState['ai']): boolean => {
  return !!aiConfig.consumption?.allowed;
};
