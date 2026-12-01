import { isAIConsumptionAllowed, showAIConsumptionTab } from '../aiConsumptionAccess';

describe('aiConsumptionAccess', () => {
  it('shows the tab when AI and consumption metrics are enabled', () => {
    expect(
      showAIConsumptionTab({
        enabled: true,
        consumption: { allowed: false, enabled: true }
      } as any)
    ).toBe(true);
  });

  it('hides the tab when AI master switch or consumption metrics are off', () => {
    expect(
      showAIConsumptionTab({
        enabled: false,
        consumption: { allowed: true, enabled: true }
      } as any)
    ).toBe(false);
    expect(
      showAIConsumptionTab({
        enabled: true,
        consumption: { allowed: true, enabled: false }
      } as any)
    ).toBe(false);
  });

  it('allows access only when consumption.allowed is true', () => {
    expect(
      isAIConsumptionAllowed({
        enabled: true,
        consumption: { allowed: true, enabled: true }
      } as any)
    ).toBe(true);
    expect(
      isAIConsumptionAllowed({
        enabled: true,
        consumption: { allowed: false, enabled: true }
      } as any)
    ).toBe(false);
  });
});
