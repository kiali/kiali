import { homeCluster } from 'config/ServerConfig';
import type { TroubleshootingHideRules, TroubleshootingProblem } from 'types/Chatbot';
import { t, t as translate } from 'utils/I18nUtils';

export type PartitionedTroubleshootingProblems = {
  hidden: TroubleshootingProblem[];
  visible: TroubleshootingProblem[];
};

export type TroubleshootingListSummary = {
  critical: number;
  problems: number;
  warning: number;
};

export type TroubleshootingHideReasonKind = 'cluster' | 'namespace' | 'problem' | 'resourceType' | 'rule';

export type TroubleshootingHideReason = {
  kind: TroubleshootingHideReasonKind;
  value: string;
};

export type ParsedTroubleshootingTarget = {
  badgeKey?: string;
  k8sKind?: string;
  kind?: string;
  name: string;
  namespace?: string;
  resourceType?: string;
};

const KIND_TO_BADGE_KEY: Record<string, string> = {
  app: 'App',
  application: 'App',
  'argocd application': 'App',
  authorizationpolicy: 'AuthorizationPolicy',
  'control plane': 'Istio',
  controlplane: 'Istio',
  daemonset: 'Workload',
  destinationrule: 'DestinationRule',
  envoyfilter: 'EnvoyFilter',
  gateway: 'Gateway',
  grafana: 'Grafana',
  grpcroute: 'GRPCRoute',
  httproute: 'HTTPRoute',
  inferencepool: 'K8sInferencePool',
  jaeger: 'TraceStore',
  k8sgateway: 'K8sGateway',
  k8sgrpcroute: 'K8sGRPCRoute',
  k8shttproute: 'K8sHTTPRoute',
  k8sinferencepool: 'K8sInferencePool',
  k8sreferencegrant: 'K8sReferenceGrant',
  k8stcproute: 'K8sTCPRoute',
  k8stlsroute: 'K8sTLSRoute',
  k8sudproute: 'K8sUDPRoute',
  namespace: 'Namespace',
  otel: 'TraceStore',
  peerauthentication: 'PeerAuthentication',
  perses: 'Perses',
  pod: 'Pod',
  prometheus: 'MetricStore',
  'prometheus (health metrics)': 'MetricStore',
  referencegrant: 'K8sReferenceGrant',
  requestauthentication: 'RequestAuthentication',
  service: 'Service',
  serviceentry: 'ServiceEntry',
  sidecar: 'Sidecar',
  tcproute: 'TCPRoute',
  telemetry: 'Telemetry',
  tempo: 'TraceStore',
  tlsroute: 'TLSRoute',
  trafficextension: 'TrafficExtension',
  udproute: 'K8sUDPRoute',
  virtualservice: 'VirtualService',
  wasmplugin: 'WasmPlugin',
  waypoint: 'Waypoint',
  workload: 'Workload',
  workloadentry: 'WorkloadEntry',
  workloadgroup: 'WorkloadGroup',
  zipkin: 'TraceStore',
  ztunnel: 'Ztunnel'
};

const RESOURCE_TYPE_TO_BADGE_KEY: Record<string, string> = {
  app: 'App',
  argoapp: 'App',
  connectivity: 'NetworkTraffic',
  control_plane: 'Istio',
  namespace: 'Namespace',
  pod: 'Pod',
  service: 'Service',
  traffic_edge: 'NetworkTraffic',
  workload: 'Workload',
  ztunnel: 'Ztunnel'
};

export const troubleshootingResourceTypeLabels = (
  translateFn: (key: string) => string = translate
): Record<string, string> => ({
  app: translateFn('Application'),
  argoapp: translateFn('ArgoCD Application'),
  connectivity: translateFn('Connectivity'),
  control_plane: translateFn('Control plane'),
  istio: translateFn('Istio Object'),
  namespace: translateFn('Namespace'),
  observability: translateFn('Observability'),
  pod: translateFn('Pod'),
  service: translateFn('Service'),
  traffic_edge: translateFn('Traffic edge'),
  workload: translateFn('Workload'),
  ztunnel: translateFn('Ztunnel')
});

export const troubleshootingRuleLabels = (
  translateFn: (key: string) => string = translate
): Record<string, string> => ({
  'conn-edge-unhealthy': translateFn('Unhealthy connectivity edge'),
  'cp-status': translateFn('Unhealthy control plane status'),
  'cp-unhealthy': translateFn('Unhealthy control plane component'),
  'dp-argo-out-of-sync': translateFn('Out-of-sync ArgoCD application'),
  'dp-config-invalid': translateFn('Invalid resource configuration'),
  'dp-namespace-unhealthy': translateFn('Unhealthy namespace'),
  'dp-resource-unhealthy': translateFn('Unhealthy data plane resource'),
  'dp-ztunnel-ds': translateFn('Unhealthy ztunnel DaemonSet'),
  'dp-ztunnel-pod': translateFn('Unready ztunnel pod'),
  'istio-not-validated': translateFn('Unvalidated Istio object'),
  'istio-validation-failed': translateFn('Istio validation error'),
  'istio-validation-warning': translateFn('Istio validation warning'),
  'k8s-pod-lifecycle': translateFn('Pod lifecycle failure'),
  'k8s-sidecar-not-ready': translateFn('Sidecar container not ready'),
  'k8s-zero-endpoints': translateFn('Service has zero endpoints'),
  'mesh-missing-sidecar': translateFn('Missing Istio sidecar'),
  'mesh-proxy-version': translateFn('Proxy version drift'),
  'mesh-xds-sync': translateFn('Envoy xDS desynchronization'),
  'obs-prometheus-health': translateFn('Prometheus health query failure'),
  'obs-unreachable': translateFn('Unreachable observability component'),
  'sec-ambient-warning': translateFn('Ambient L7 policy warning'),
  'sec-ambient-waypoint': translateFn('Ambient L7 policy missing waypoint'),
  'sec-namespace-mtls': translateFn('Namespace mTLS disabled or partial'),
  'sec-plaintext-edge': translateFn('Plaintext traffic edge'),
  'traffic-blackhole': translateFn('BlackHoleCluster traffic'),
  'traffic-edge-unhealthy': translateFn('Failing or degraded traffic edge'),
  'traffic-high-latency': translateFn('High traffic latency'),
  'traffic-passthrough': translateFn('PassthroughCluster traffic')
});

export const getRuleDisplayLabel = (ruleId: string, translateFn: (key: string) => string = translate): string => {
  const known = troubleshootingRuleLabels(translateFn)[ruleId];
  if (known) {
    return known;
  }
  return ruleId;
};

export const getResourceTypeDisplayLabel = (
  resourceType: string,
  translateFn: (key: string) => string = translate
): string => {
  const known = troubleshootingResourceTypeLabels(translateFn)[resourceType];
  if (known) {
    return known;
  }
  return resourceType;
};

const nestedKind = (kindPart: string): string | undefined => kindPart.match(/\(([^)]+)\)\s*$/)?.[1];

const parseTargetFallback = (problem: TroubleshootingProblem): ParsedTroubleshootingTarget => {
  const raw = (problem.target ?? '').trim();
  const fallbackNs = problem.namespace || undefined;

  if (raw.includes('→')) {
    return {
      badgeKey: 'NetworkTraffic',
      name: raw,
      namespace: fallbackNs
    };
  }

  let kindPart = '';
  let rest = raw;
  const colonIdx = raw.indexOf(':');
  if (colonIdx > 0) {
    kindPart = raw.slice(0, colonIdx).trim();
    rest = raw.slice(colonIdx + 1).trim();
  }

  const baseKind = kindPart.replace(/\s*\([^)]*\)\s*$/, '').trim();
  const badgeKey = KIND_TO_BADGE_KEY[baseKind.toLowerCase()] ?? KIND_TO_BADGE_KEY[raw.toLowerCase()];
  const k8sKind = nestedKind(kindPart);

  if (baseKind.toLowerCase() === 'namespace') {
    const nsName = rest.replace(/\s*\([^)]*\)\s*$/, '').trim();
    return {
      badgeKey: 'Namespace',
      kind: 'Namespace',
      name: nsName,
      namespace: fallbackNs ?? nsName,
      resourceType: 'namespace'
    };
  }

  const slashIdx = rest.indexOf('/');
  if (slashIdx > 0) {
    const ns = rest.slice(0, slashIdx).trim();
    const name = rest.slice(slashIdx + 1).trim();
    if (ns.toLowerCase() === 'ztunnel') {
      return {
        badgeKey: 'Ztunnel',
        kind: kindPart || 'Pod',
        name: rest,
        namespace: fallbackNs,
        resourceType: 'ztunnel'
      };
    }
    return {
      badgeKey,
      k8sKind: k8sKind ?? (badgeKey === 'Pod' ? 'Pod' : undefined),
      kind: kindPart || undefined,
      name,
      namespace: fallbackNs ?? ns
    };
  }

  if (rest.toLowerCase() === 'ztunnel') {
    return {
      badgeKey: 'Ztunnel',
      kind: kindPart || 'DaemonSet',
      name: rest,
      namespace: fallbackNs,
      resourceType: 'ztunnel'
    };
  }

  return {
    badgeKey,
    kind: kindPart || undefined,
    name: rest,
    namespace: fallbackNs
  };
};

export const parseTroubleshootingTarget = (problem: TroubleshootingProblem): ParsedTroubleshootingTarget => {
  const namespace = problem.resource?.namespace || problem.istioObject?.namespace || problem.namespace || undefined;

  if (problem.istioObject) {
    const { group, kind, name } = problem.istioObject;
    const isK8sGateway = kind === 'Gateway' && group === 'gateway.networking.k8s.io';
    return {
      badgeKey: isK8sGateway ? 'K8sGateway' : (KIND_TO_BADGE_KEY[kind.toLowerCase()] ?? kind),
      kind,
      name,
      namespace,
      resourceType: problem.resource?.type ?? 'istio'
    };
  }

  if (problem.resource) {
    const { group, kind, name, type } = problem.resource;
    let badgeKey: string | undefined;
    if (type === 'observability') {
      badgeKey = KIND_TO_BADGE_KEY[name.toLowerCase()] ?? 'MetricStore';
    } else if (type === 'istio' && kind) {
      const isK8sGateway = kind === 'Gateway' && group === 'gateway.networking.k8s.io';
      badgeKey = isK8sGateway ? 'K8sGateway' : (KIND_TO_BADGE_KEY[kind.toLowerCase()] ?? kind);
    } else {
      badgeKey = RESOURCE_TYPE_TO_BADGE_KEY[type] ?? (kind ? KIND_TO_BADGE_KEY[kind.toLowerCase()] : undefined);
    }

    return {
      badgeKey,
      k8sKind: type === 'pod' ? (kind ?? 'Pod') : type === 'workload' ? kind : undefined,
      kind: kind || undefined,
      name,
      namespace,
      resourceType: type
    };
  }

  return parseTargetFallback(problem);
};

const LONG_HEX_HASH_REGEX = /\b([0-9a-f]{12,64})\b/gi;

export const truncateLongHashes = (text: string): string =>
  text.replace(LONG_HEX_HASH_REGEX, match => `${match.slice(0, 8)}...`);

// Strips redundant `<Kind> "<name>" ` prefixes from problem.problem when the row already displays the badge and name,
// and shortens long SHA hashes to 8 characters.
export const cleanProblemText = (problem: TroubleshootingProblem, parsed: ParsedTroubleshootingTarget): string => {
  let text = (problem.problem ?? '').trim();
  if (parsed.name) {
    const candidates = [
      parsed.kind ? `${parsed.kind} "${parsed.name}" ` : '',
      parsed.kind ? `${parsed.kind} '${parsed.name}' ` : '',
      `"${parsed.name}" `
    ].filter(Boolean);

    for (const prefix of candidates) {
      if (text.startsWith(prefix)) {
        text = text.slice(prefix.length).trim();
        break;
      }
    }
  }
  return truncateLongHashes(text);
};

// Returns true when the impact text only repeats the object name/namespace validation failure already shown in the checks list.
export const isRedundantProblemImpact = (problem: TroubleshootingProblem): boolean => {
  const checks = problem.checks ?? [];
  if (checks.length > 0) {
    return true;
  }
  const impact = (problem.impact ?? '').trim();
  if (!impact) {
    return true;
  }
  if (
    /in namespace "[^"]+" (fails validation|is valid but has warning validation checks|was not validated|is not healthy)\.$/i.test(
      impact
    )
  ) {
    return true;
  }
  return false;
};

export const getProblemHideReasons = (
  problem: TroubleshootingProblem,
  hideRules: TroubleshootingHideRules
): TroubleshootingHideReason[] => {
  const reasons: TroubleshootingHideReason[] = [];
  if (hideRules.problemIds.includes(problem.id)) {
    reasons.push({ kind: 'problem', value: problem.id });
  }
  if (problem.ruleId && hideRules.ruleIds.includes(problem.ruleId)) {
    reasons.push({ kind: 'rule', value: problem.ruleId });
  }
  const cluster = problem.cluster || homeCluster?.name;
  if (cluster && hideRules.clusters?.includes(cluster)) {
    reasons.push({ kind: 'cluster', value: cluster });
  }
  const parsed = parseTroubleshootingTarget(problem);
  const namespace = problem.namespace || parsed.namespace;
  if (namespace && hideRules.namespaces.includes(namespace)) {
    reasons.push({ kind: 'namespace', value: namespace });
  }
  const resourceType = problem.resource?.type ?? parsed.resourceType;
  if (resourceType && hideRules.resourceTypes.includes(resourceType)) {
    reasons.push({ kind: 'resourceType', value: resourceType });
  }
  return reasons;
};

export const isProblemHidden = (problem: TroubleshootingProblem, hideRules: TroubleshootingHideRules): boolean =>
  getProblemHideReasons(problem, hideRules).length > 0;

export const countActiveHideRules = (hideRules: TroubleshootingHideRules): number =>
  (hideRules.clusters?.length ?? 0) +
  hideRules.namespaces.length +
  hideRules.problemIds.length +
  hideRules.resourceTypes.length +
  hideRules.ruleIds.length;

export const partitionTroubleshootingProblems = (
  problems: TroubleshootingProblem[],
  hideRules: TroubleshootingHideRules
): PartitionedTroubleshootingProblems => {
  const hidden: TroubleshootingProblem[] = [];
  const visible: TroubleshootingProblem[] = [];

  problems.forEach(problem => {
    if (isProblemHidden(problem, hideRules)) {
      hidden.push(problem);
    } else {
      visible.push(problem);
    }
  });

  return { hidden, visible };
};

export const summarizeTroubleshootingProblems = (problems: TroubleshootingProblem[]): TroubleshootingListSummary => {
  let critical = 0;
  let warning = 0;

  problems.forEach(problem => {
    if (problem.severity === 'critical') {
      critical += 1;
    } else if (problem.severity === 'warning') {
      warning += 1;
    }
  });

  return { critical, problems: problems.length, warning };
};

export const troubleshootingDetail = (summary: TroubleshootingListSummary): string => {
  const detected =
    summary.problems === 1 ? t('1 problem detected') : t('{{count}} problems detected', { count: summary.problems });

  return `${detected} (${t('{{count}} critical', { count: summary.critical })}, ${t('{{count}} warning', { count: summary.warning })})`;
};

export const matchesProblemSearch = (problem: TroubleshootingProblem, query: string): boolean => {
  if (!query) {
    return true;
  }
  const parsed = parseTroubleshootingTarget(problem);
  const haystacks = [
    problem.id,
    problem.ruleId,
    problem.title,
    problem.problem,
    problem.impact,
    problem.category,
    problem.target,
    problem.namespace ?? '',
    problem.cluster ?? '',
    parsed.name,
    parsed.namespace ?? '',
    parsed.kind ?? '',
    parsed.resourceType ?? '',
    ...(problem.checks ?? []).flatMap(c => [c.code, c.message, c.path ?? ''])
  ];
  return haystacks.some(h => h.toLowerCase().includes(query));
};
