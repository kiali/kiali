import { serverConfig, setServerConfig } from 'config/ServerConfig';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { parseTroubleshootingTarget } from '../partitionTroubleshooting';
import type { TroubleshootingResourceLink } from '../troubleshootingResourceLink';
import { getTroubleshootingResourceLink } from '../troubleshootingResourceLink';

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

const linkFor = (problem: TroubleshootingProblem): TroubleshootingResourceLink | undefined =>
  getTroubleshootingResourceLink(problem, parseTroubleshootingTarget(problem), time);

describe('getTroubleshootingResourceLink', () => {
  it('returns an Istio object config link', () => {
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
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Workload',
      to: '/namespaces/bookinfo/workloads/details-v1?type=Deployment&duration=300&refresh=60000'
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
          resource: { kind: 'Pod', name: 'reviews-v2-pod', namespace: 'bookinfo', type: 'pod' },
          target: 'Pod: bookinfo/reviews-v2-pod'
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-resource',
      label: 'View Pod',
      to: '/namespaces/bookinfo/workloads/reviews-v2-pod?type=Pod&duration=300&refresh=60000'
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
        })
      )
    ).toEqual({
      dataTest: 'ai-troubleshooting-view-mesh',
      label: 'View Mesh',
      to: '/mesh?meshKiali=true&meshLayout=dagre&duration=300&refresh=60000'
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

describe('multicluster troubleshooting resource links', () => {
  const originalConfig = serverConfig;
  const eastCluster = {
    accessible: true,
    apiEndpoint: '',
    isKialiHome: true,
    kialiInstances: [],
    name: 'east',
    secretName: ''
  };

  beforeEach(() => {
    setServerConfig({
      ...originalConfig,
      clusters: { east: eastCluster, west: { ...eastCluster, isKialiHome: false, name: 'west' } }
    });
  });

  afterEach(() => {
    setServerConfig(originalConfig);
  });

  const remoteResources: Array<{
    overrides: Partial<TroubleshootingProblem>;
    standalonePath: string;
  }> = [
    {
      overrides: {
        istioObject: {
          group: 'networking.istio.io',
          kind: 'Gateway',
          name: 'gateway',
          namespace: 'bookinfo',
          version: 'v1'
        }
      },
      standalonePath: '/namespaces/bookinfo/istio/networking.istio.io/v1/Gateway/gateway'
    },
    {
      overrides: {
        resource: { kind: 'Deployment', name: 'reviews-v2', namespace: 'bookinfo', type: 'workload' }
      },
      standalonePath: '/namespaces/bookinfo/workloads/reviews-v2'
    },
    {
      overrides: {
        resource: { kind: 'Pod', name: 'reviews-v2-pod', namespace: 'bookinfo', type: 'pod' }
      },
      standalonePath: '/namespaces/bookinfo/workloads/reviews-v2-pod'
    },
    {
      overrides: {
        resource: { kind: 'Service', name: 'reviews', namespace: 'bookinfo', type: 'service' }
      },
      standalonePath: '/namespaces/bookinfo/services/reviews'
    },
    {
      overrides: {
        resource: { kind: 'Application', name: 'reviews', namespace: 'bookinfo', type: 'app' }
      },
      standalonePath: '/namespaces/bookinfo/applications/reviews'
    },
    {
      overrides: {
        resource: { kind: 'Namespace', name: 'bookinfo', namespace: 'bookinfo', type: 'namespace' }
      },
      standalonePath: '/namespaces/bookinfo'
    }
  ];

  it.each(remoteResources)('keeps the finding cluster for $standalonePath', ({ overrides, standalonePath }) => {
    const problem = makeProblem({ ...overrides, cluster: 'west' });
    const standaloneUrl = new URL(linkFor(problem)?.to ?? '/', 'http://localhost');

    expect(standaloneUrl.pathname).toBe(standalonePath);
    expect(standaloneUrl.searchParams.get('clusterName')).toBe('west');
  });
});
