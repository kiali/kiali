import type { TroubleshootingProblem } from 'types/Chatbot';

/** Mock payload for POST /api/ai/troubleshooting used by Troubleshooting page tests. */
export const mockTroubleshootingProblems: TroubleshootingProblem[] = [
  {
    category: 'data_plane',
    id: 'sp-001',
    impact: 'Requests to productpage are failing',
    namespace: 'bookinfo',
    problem: 'Service productpage is returning 5xx errors.',
    resource: {
      kind: 'Service',
      name: 'productpage',
      namespace: 'bookinfo',
      type: 'service'
    },
    ruleId: 'dp-resource-unhealthy',
    severity: 'critical',
    suggestedActions: [
      {
        description: 'Analyze productpage errors',
        prompt: 'Why is productpage returning 5xx errors?',
        type: 'Analyze'
      }
    ],
    suggestedPrompt: 'Why is productpage failing?',
    target: 'Service: bookinfo/productpage',
    title: 'High HTTP 5xx error rate'
  },
  {
    category: 'data_plane',
    id: 'sp-wl-001',
    impact:
      'Workload (ReplicaSet) "kiali-traffic-generator" in namespace "bookinfo" is running without an Istio sidecar.',
    namespace: 'bookinfo',
    problem: 'missing Istio sidecar in injection-enabled namespace',
    resource: {
      kind: 'ReplicaSet',
      name: 'kiali-traffic-generator',
      namespace: 'bookinfo',
      type: 'workload'
    },
    ruleId: 'mesh-missing-sidecar',
    severity: 'warning',
    suggestedPrompt: 'Why is the sidecar missing?',
    target: 'Workload (ReplicaSet): bookinfo/kiali-traffic-generator',
    title: 'Workload kiali-traffic-generator is misconfigured'
  },
  {
    category: 'observability_stack',
    id: 'sp-prom-001',
    impact: 'Metrics are unavailable',
    problem: 'Prometheus endpoint is unreachable',
    resource: {
      kind: 'ObservabilityComponent',
      name: 'Prometheus',
      type: 'observability'
    },
    ruleId: 'obs-unreachable',
    severity: 'critical',
    suggestedPrompt: 'Why is Prometheus unreachable?',
    target: 'Prometheus',
    title: 'Prometheus is down'
  },
  {
    category: 'istio_objects',
    checks: [
      {
        code: 'KIA1107',
        message: 'Subset not found',
        path: 'spec/http[0]/route[1]/destination',
        severity: 'warning',
        suggestedPrompt: 'Why is route 1 missing a subset?'
      }
    ],
    id: 'sp-vs-001',
    impact: 'VirtualService "reviews" in namespace "bookinfo" fails validation.',
    istioObject: {
      group: 'networking.istio.io',
      kind: 'VirtualService',
      name: 'reviews',
      namespace: 'bookinfo',
      version: 'v1'
    },
    namespace: 'bookinfo',
    problem: 'VirtualService "reviews" fails validation',
    resource: {
      group: 'networking.istio.io',
      kind: 'VirtualService',
      name: 'reviews',
      namespace: 'bookinfo',
      type: 'istio',
      version: 'v1'
    },
    ruleId: 'istio-validation-warning',
    severity: 'warning',
    suggestedActions: [
      {
        description: 'Analyze VirtualService reviews',
        prompt: 'Analyze the YAML of VirtualService reviews',
        type: 'Analyze'
      }
    ],
    suggestedPrompt: 'Why does VirtualService reviews fail validation?',
    target: 'VirtualService: bookinfo/reviews',
    title: 'VirtualService reviews is invalid'
  }
];

export const mockTroubleshootingIssues = mockTroubleshootingProblems;
