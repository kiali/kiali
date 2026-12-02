import {
  emptyTroubleshootingHideRules,
  HIDDEN_PROBLEMS_RULES_KEY,
  readTroubleshootingHideRules,
  writeTroubleshootingHideRules
} from '../TroubleshootingStorage';

describe('TroubleshootingStorage', () => {
  beforeEach(() => {
    sessionStorage.clear();
  });

  it('round-trips hide rules and ignores invalid session data', () => {
    expect(readTroubleshootingHideRules()).toEqual(emptyTroubleshootingHideRules());

    const rules = {
      clusters: ['west', 'east'],
      namespaces: ['bookinfo', 'alpha'],
      problemIds: ['prob-1'],
      resourceTypes: ['service', 'observability'],
      ruleIds: ['dp-resource-unhealthy']
    };
    writeTroubleshootingHideRules(rules);
    expect(readTroubleshootingHideRules()).toEqual(rules);

    sessionStorage.setItem(HIDDEN_PROBLEMS_RULES_KEY, '["prob-1"]');
    expect(readTroubleshootingHideRules()).toEqual(emptyTroubleshootingHideRules());

    sessionStorage.setItem(HIDDEN_PROBLEMS_RULES_KEY, 'not-json');
    expect(readTroubleshootingHideRules()).toEqual(emptyTroubleshootingHideRules());
  });
});
