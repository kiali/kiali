import type { TroubleshootingHideRules } from 'types/Chatbot';

export const HIDDEN_PROBLEMS_RULES_KEY = 'kiali-troubleshooting-hidden-rules';

export const emptyTroubleshootingHideRules = (): TroubleshootingHideRules => ({
  clusters: [],
  namespaces: [],
  problemIds: [],
  resourceTypes: [],
  ruleIds: []
});

const sanitizeStringList = (value: unknown): string[] => {
  if (!Array.isArray(value)) {
    return [];
  }
  const seen = new Set<string>();
  const out: string[] = [];
  value.forEach(item => {
    if (typeof item === 'string') {
      const trimmed = item.trim();
      if (trimmed.length > 0 && !seen.has(trimmed)) {
        seen.add(trimmed);
        out.push(trimmed);
      }
    }
  });
  return out;
};

// Hide rules the user configured in this browser tab. Redux is the live copy;
// sessionStorage restores them after a full reload so a refetch keeps the same rules active.
export const readTroubleshootingHideRules = (): TroubleshootingHideRules => {
  try {
    if (typeof sessionStorage === 'undefined') {
      return emptyTroubleshootingHideRules();
    }
    const raw = sessionStorage.getItem(HIDDEN_PROBLEMS_RULES_KEY);
    if (!raw) {
      return emptyTroubleshootingHideRules();
    }
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return emptyTroubleshootingHideRules();
    }
    const record = parsed as Record<string, unknown>;
    return {
      clusters: sanitizeStringList(record.clusters),
      namespaces: sanitizeStringList(record.namespaces),
      problemIds: sanitizeStringList(record.problemIds),
      resourceTypes: sanitizeStringList(record.resourceTypes),
      ruleIds: sanitizeStringList(record.ruleIds)
    };
  } catch {
    return emptyTroubleshootingHideRules();
  }
};

export const writeTroubleshootingHideRules = (rules: TroubleshootingHideRules): void => {
  try {
    if (typeof sessionStorage === 'undefined') {
      return;
    }
    sessionStorage.setItem(HIDDEN_PROBLEMS_RULES_KEY, JSON.stringify(rules));
  } catch {
    // Session storage can be unavailable (private mode, blocked storage).
  }
};
