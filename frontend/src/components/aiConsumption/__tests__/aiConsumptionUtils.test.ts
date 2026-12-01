import { formatBudgetIntervalTitle, formatConsumptionRangeTitle } from '../aiConsumptionUtils';

const translate = (key: string, options?: Record<string, unknown>): string => {
  if (!options) {
    return key;
  }
  return Object.entries(options).reduce((text, [name, value]) => text.replace(`{{${name}}}`, String(value)), key);
};

describe('formatConsumptionRangeTitle', () => {
  it('formats a single week without AI Consumption prefix', () => {
    const monday = new Date(Date.UTC(2026, 9, 26)).getTime(); // Oct 26 2026
    const title = formatConsumptionRangeTitle(translate, 'weekly', monday, monday);

    expect(title).toMatch(/^Week \d+ /);
    expect(title).not.toContain('AI Consumption');
  });

  it('formats a week range without AI Consumption prefix', () => {
    const from = new Date(Date.UTC(2026, 9, 26)).getTime();
    const to = new Date(Date.UTC(2026, 10, 23)).getTime();
    const title = formatConsumptionRangeTitle(translate, 'weekly', from, to);

    expect(title).toMatch(/^Week \d+ .* - Week \d+ /);
    expect(title).not.toContain('AI Consumption');
  });

  it('formats a month range without AI Consumption prefix', () => {
    const from = new Date(Date.UTC(2026, 9, 1)).getTime();
    const to = new Date(Date.UTC(2026, 10, 1)).getTime();
    const title = formatConsumptionRangeTitle(translate, 'monthly', from, to);

    expect(title).toMatch(/ - /);
    expect(title).not.toContain('AI Consumption');
    expect(title).not.toMatch(/^Week /);
  });
});

describe('formatBudgetIntervalTitle', () => {
  it('formats known intervals', () => {
    expect(formatBudgetIntervalTitle(translate, 'weekly')).toBe('Budget (weekly)');
    expect(formatBudgetIntervalTitle(translate, 'monthly')).toBe('Budget (monthly)');
    expect(formatBudgetIntervalTitle(translate, 'daily')).toBe('Budget (daily)');
  });
});
