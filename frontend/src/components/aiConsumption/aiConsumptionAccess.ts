import type { KialiAppState } from 'store/Store';

/** Cluster AI Consumption metrics feature is on (tab can appear on the Kiali workload). */
export const showAIConsumptionTab = (aiConfig: KialiAppState['ai']): boolean => {
  return !!(aiConfig.enabled && aiConfig.consumption?.enabled);
};

/** Current user may open/use the AI Consumption view. */
export const isAIConsumptionAllowed = (aiConfig: KialiAppState['ai']): boolean => {
  return !!aiConfig.consumption?.allowed;
};
