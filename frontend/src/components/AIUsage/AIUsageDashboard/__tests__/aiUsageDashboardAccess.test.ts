import { isAIUsageDashboardAllowed, showAIUsageDashboardTab } from '../aiUsageDashboardAccess';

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
