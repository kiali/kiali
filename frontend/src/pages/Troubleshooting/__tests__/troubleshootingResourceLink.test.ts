import type { TroubleshootingProblem } from 'types/Chatbot';
import { parseTroubleshootingTarget } from '../partitionTroubleshooting';
import type { TroubleshootingResourceLink } from '../troubleshootingResourceLink';
import { getTroubleshootingResourceLink, toOssmcConsoleUrl } from '../troubleshootingResourceLink';

const time = { duration: 300, refresh: 60000 };

const makeProblem = (overrides: Partial<TroubleshootingProblem>): TroubleshootingProblem => ({
  category: 'data_plane',
  id: 'prob-1',
  impact: 'Impact',
  problem: 'Problem',
  ruleId: 'dp-resource-unhealthy',
  target: 'reviews',
  title: 'Title',
  ...overrides
});

const linkFor = (problem: TroubleshootingProblem, isOssmc = false): TroubleshootingResourceLink | undefined =>
  getTroubleshootingResourceLink(problem, parseTroubleshootingTarget(problem), { ...time, isOssmc });

describe('getTroubleshootingResourceLink', () => {
  it('returns an Istio object config link for Kiali and OSSMC', () => {
    const problem = makeProblem({
      category: 'istio_objects',
      id: 'istio-bookinfo-gateway-bookinfo-gateway',
      impact: 'Gateway bookinfo-gateway fails validation',
      istioObject: {
        group: 'networking.istio.io',
        kind: 'Gateway',
        name: 'bookinfo-gateway',
        namespace: 'bookinfo',
        version: 'v1'
      },
      namespace: 'bookinfo',
      problem: 'fails validation',
      resource: {
        group: 'networking.istio.io',
        kind: 'Gateway',
        name: 'bookinfo-gateway',
        namespace: 'bookinfo',
        type: 'istio',
        version: 'v1'
      },
      target: 'Gateway: bookinfo/bookinfo-gateway'
    });

    expect(linkFor(problem)).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View IstioObject',
      to: '/namespaces/bookinfo/istio/networking.istio.io/v1/Gateway/bookinfo-gateway'
    });
    expect(linkFor(problem, true)).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View IstioObject',
      to: '/k8s/ns/bookinfo/networking.istio.io~v1~Gateway/bookinfo-gateway/ossmconsole'
    });
  });

  it('returns workload, service, application, namespace, pod, and observability mesh links', () => {
    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'ReplicaSet', name: 'kiali-traffic-generator', namespace: 'bookinfo', type: 'workload' },
          target: 'Workload (ReplicaSet): bookinfo/kiali-traffic-generator'
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Workload',
      to: '/namespaces/bookinfo/workloads/kiali-traffic-generator?type=ReplicaSet&duration=300&refresh=60000'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Deployment', name: 'details-v1', namespace: 'bookinfo', type: 'workload' },
          target: 'Workload (Deployment): bookinfo/details-v1'
        }),
        true
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Workload',
      to: '/k8s/ns/bookinfo/deployments/details-v1/ossmconsole'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Service', name: 'details', namespace: 'bookinfo', type: 'service' },
          target: 'Service: bookinfo/details'
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Service',
      to: '/namespaces/bookinfo/services/details?duration=300&refresh=60000'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Service', name: 'details', namespace: 'bookinfo', type: 'service' },
          target: 'Service: bookinfo/details'
        }),
        true
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Service',
      to: '/k8s/ns/bookinfo/services/details/ossmconsole'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Application', name: 'details', namespace: 'bookinfo', type: 'app' },
          target: 'Application: bookinfo/details'
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Application',
      to: '/namespaces/bookinfo/applications/details?duration=300&refresh=60000'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Application', name: 'details', namespace: 'bookinfo', type: 'app' },
          target: 'Application: bookinfo/details'
        }),
        true
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Application',
      to: '/ossmconsole/applications/bookinfo/details?duration=300&refresh=60000'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Namespace', name: 'bookinfo', namespace: 'bookinfo', type: 'namespace' },
          target: 'Namespace: bookinfo'
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Namespace',
      to: '/namespaces/bookinfo?duration=300&refresh=60000'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Namespace', name: 'bookinfo', namespace: 'bookinfo', type: 'namespace' },
          target: 'Namespace: bookinfo'
        }),
        true
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Namespace',
      to: '/k8s/cluster/projects/bookinfo/ossmconsole'
    });

    expect(
      linkFor(
        makeProblem({
          namespace: 'bookinfo',
          resource: { kind: 'Pod', name: 'reviews-v2-pod', namespace: 'bookinfo', type: 'pod' },
          target: 'Pod: bookinfo/reviews-v2-pod'
        }),
        true
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Pod',
      to: '/k8s/ns/bookinfo/pods/reviews-v2-pod/ossmconsole'
    });

    expect(
      linkFor(
        makeProblem({
          category: 'observability_stack',
          resource: { kind: 'ObservabilityComponent', name: 'Prometheus', type: 'observability' },
          target: 'Prometheus'
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-mesh',
      label: 'View Mesh',
      to: '/mesh?meshKiali=true&meshLayout=dagre&duration=300&refresh=60000'
    });

    expect(
      linkFor(
        makeProblem({
          category: 'observability_stack',
          resource: { kind: 'ObservabilityComponent', name: 'Grafana', type: 'observability' },
          target: 'Grafana'
        }),
        true
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-mesh',
      label: 'View Mesh',
      to: '/ossmconsole/mesh?meshKiali=true&meshLayout=dagre&duration=300&refresh=60000'
    });
  });

  it('returns undefined for unsupported targets such as traffic edges', () => {
    expect(
      linkFor(
        makeProblem({
          category: 'traffic',
          resource: { kind: 'TrafficEdge', name: 'productpage → reviews', namespace: 'bookinfo', type: 'traffic_edge' },
          target: 'productpage → reviews'
        })
      )
    ).toBeUndefined();
  });
});

describe('toOssmcConsoleUrl', () => {
  it('maps overview and graph/namespaces paths', () => {
    expect(toOssmcConsoleUrl('/overview?refresh=60000&duration=300')).toBe(
      '/ossmconsole/overview?refresh=60000&duration=300'
    );
    expect(toOssmcConsoleUrl('/graph/namespaces?namespaces=bookinfo&duration=300')).toBe(
      '/ossmconsole/graph?namespaces=bookinfo&duration=300'
    );
  });
});
