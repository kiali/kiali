import type { TroubleshootingHideRules, TroubleshootingProblem } from 'types/Chatbot';
import { emptyTroubleshootingHideRules } from 'utils/TroubleshootingStorage';
import {
  cleanProblemText,
  countActiveHideRules,
  getProblemHideReasons,
  isRedundantProblemImpact,
  matchesProblemSearch,
  parseTroubleshootingTarget,
  partitionTroubleshootingProblems,
  summarizeTroubleshootingProblems,
  troubleshootingDetail
} from '../partitionTroubleshooting';

const makeProblem = (overrides: Partial<TroubleshootingProblem> = {}): TroubleshootingProblem => ({
  category: 'data_plane',
  id: 'dp-default-bookinfo-workload-reviews',
  impact: 'Workload is unhealthy',
  namespace: 'bookinfo',
  problem: 'health is DEGRADED',
  resource: { kind: 'Deployment', name: 'reviews', namespace: 'bookinfo', type: 'workload' },
  ruleId: 'dp-resource-unhealthy',
  severity: 'warning',
  target: 'Workload (Deployment): bookinfo/reviews',
  title: 'Workload "reviews" is DEGRADED',
  ...overrides
});

describe('partitionTroubleshootingProblems', () => {
  it('partitions problems by id, ruleId, cluster, namespace, and resourceType', () => {
    const p1 = makeProblem({
      cluster: 'east',
      id: 'p1',
      namespace: 'bookinfo',
      resource: { name: 'productpage', namespace: 'bookinfo', type: 'service' },
      ruleId: 'dp-resource-unhealthy',
      severity: 'critical'
    });
    const p2 = makeProblem({
      cluster: 'west',
      id: 'p2',
      namespace: 'alpha',
      resource: { name: 'details', namespace: 'alpha', type: 'workload' },
      ruleId: 'mesh-missing-sidecar',
      severity: 'warning'
    });
    const p3 = makeProblem({
      category: 'observability_stack',
      id: 'obs-prometheus',
      namespace: undefined,
      resource: { kind: 'ObservabilityComponent', name: 'Prometheus', type: 'observability' },
      ruleId: 'obs-unreachable',
      severity: 'critical',
      target: 'Prometheus',
      title: 'Prometheus is UNREACHABLE'
    });

    const rules: TroubleshootingHideRules = {
      ...emptyTroubleshootingHideRules(),
      namespaces: ['bookinfo'],
      resourceTypes: ['observability']
    };

    const partitioned = partitionTroubleshootingProblems([p1, p2, p3], rules);
    expect(partitioned.visible.map(p => p.id)).toEqual(['p2']);
    expect(partitioned.hidden.map(p => p.id)).toEqual(['p1', 'obs-prometheus']);
    expect(getProblemHideReasons(p1, rules)).toEqual([{ kind: 'namespace', value: 'bookinfo' }]);
    expect(getProblemHideReasons(p3, rules)).toEqual([{ kind: 'resourceType', value: 'observability' }]);
    expect(countActiveHideRules(rules)).toBe(2);

    const byClusterRules: TroubleshootingHideRules = {
      ...emptyTroubleshootingHideRules(),
      clusters: ['east']
    };
    const byCluster = partitionTroubleshootingProblems([p1, p2], byClusterRules);
    expect(byCluster.visible.map(p => p.id)).toEqual(['p2']);
    expect(byCluster.hidden.map(p => p.id)).toEqual(['p1']);
    expect(getProblemHideReasons(p1, byClusterRules)).toEqual([{ kind: 'cluster', value: 'east' }]);
    expect(countActiveHideRules(byClusterRules)).toBe(1);

    const byRule = partitionTroubleshootingProblems([p1, p2], {
      ...emptyTroubleshootingHideRules(),
      ruleIds: ['mesh-missing-sidecar']
    });
    expect(byRule.visible.map(p => p.id)).toEqual(['p1']);
    expect(byRule.hidden.map(p => p.id)).toEqual(['p2']);
  });
});

describe('troubleshooting helpers', () => {
  it('summarizes problem severities', () => {
    const summary = summarizeTroubleshootingProblems([
      makeProblem({ id: 'a', severity: 'critical' }),
      makeProblem({ id: 'b', severity: 'warning' }),
      makeProblem({ id: 'c', severity: 'info' })
    ]);

    expect(summary).toEqual({ critical: 1, problems: 3, warning: 1 });
    expect(troubleshootingDetail(summary)).toContain('{{count}} problems detected {"count":3}');
    expect(troubleshootingDetail(summary)).toContain('{{count}} critical {"count":1}');
    expect(troubleshootingDetail(summary)).toContain('{{count}} warning {"count":1}');
  });

  it('parses structured resources and cleans redundant text', () => {
    const drProb = makeProblem({
      category: 'istio_objects',
      checks: [{ code: 'KIA0203', message: 'No matching host', severity: 'critical' }],
      id: 'istio-bookinfo-destinationrule-reviews',
      impact: 'DestinationRule "reviews" in namespace "bookinfo" fails validation.',
      istioObject: {
        group: 'networking.istio.io',
        kind: 'DestinationRule',
        name: 'reviews',
        namespace: 'bookinfo',
        version: 'v1'
      },
      problem: 'DestinationRule "reviews" fails validation',
      resource: {
        group: 'networking.istio.io',
        kind: 'DestinationRule',
        name: 'reviews',
        namespace: 'bookinfo',
        type: 'istio',
        version: 'v1'
      },
      ruleId: 'istio-validation-failed',
      severity: 'critical',
      target: 'DestinationRule: bookinfo/reviews'
    });

    const parsed = parseTroubleshootingTarget(drProb);
    expect(parsed).toEqual({
      badgeKey: 'DestinationRule',
      kind: 'DestinationRule',
      name: 'reviews',
      namespace: 'bookinfo',
      resourceType: 'istio'
    });
    expect(cleanProblemText(drProb, parsed)).toBe('fails validation');
    expect(isRedundantProblemImpact(drProb)).toBe(true);

    const wlProb = makeProblem({
      impact: 'Workload (Deployment) "reviews-v2" in namespace "bookinfo" is not healthy. (mesh mode: Sidecar)',
      problem: 'health is DEGRADED',
      resource: { kind: 'Deployment', name: 'reviews-v2', namespace: 'bookinfo', type: 'workload' }
    });
    const parsedWl = parseTroubleshootingTarget(wlProb);
    expect(parsedWl).toEqual({
      badgeKey: 'Workload',
      k8sKind: 'Deployment',
      kind: 'Deployment',
      name: 'reviews-v2',
      namespace: 'bookinfo',
      resourceType: 'workload'
    });
    expect(isRedundantProblemImpact(wlProb)).toBe(false);

    const shaProb = makeProblem({
      problem:
        'proxy version a7556f3c898f59f6bff392afb1debc5081f59044b679e80957ed3b24d26e0eaa differs from control plane 1.31.1',
      resource: { kind: 'Deployment', name: 'details-v1', namespace: 'bookinfo', type: 'workload' }
    });
    expect(cleanProblemText(shaProb, parseTroubleshootingTarget(shaProb))).toBe(
      'proxy version a7556f3c... differs from control plane 1.31.1'
    );

    const k8sGwProb = makeProblem({
      category: 'istio_objects',
      id: 'istio-bookinfo-gateway.networking.k8s.io-gateway-bookinfo-gw',
      istioObject: {
        group: 'gateway.networking.k8s.io',
        kind: 'Gateway',
        name: 'bookinfo-gw',
        namespace: 'bookinfo',
        version: 'v1'
      },
      resource: {
        group: 'gateway.networking.k8s.io',
        kind: 'Gateway',
        name: 'bookinfo-gw',
        namespace: 'bookinfo',
        type: 'istio',
        version: 'v1'
      },
      target: 'Gateway: bookinfo/bookinfo-gw'
    });
    expect(parseTroubleshootingTarget(k8sGwProb).badgeKey).toBe('K8sGateway');
  });

  it('matches search queries against ruleId, check codes, namespaces, and resource names', () => {
    const prob = makeProblem({
      checks: [{ code: 'KIA1107', message: 'Subset not found', path: 'spec/http[0]' }],
      namespace: 'alpha',
      ruleId: 'istio-validation-warning'
    });

    expect(matchesProblemSearch(prob, 'kia1107')).toBe(true);
    expect(matchesProblemSearch(prob, 'alpha')).toBe(true);
    expect(matchesProblemSearch(prob, 'istio-validation-warning')).toBe(true);
    expect(matchesProblemSearch(prob, 'nonexistent')).toBe(false);
  });
});
