import type { APIRequestContext } from '@playwright/test';

import { NodeAttr } from './graphSelect';
import { discoverKialiRuntimeInfo } from './kialiCaching';
import { kubectlExec, kubectlNamespaceExists } from './kubectl';
import { kialiUrl } from './kialiUrl';

type ProxyStatus = {
  CDS?: string;
  EDS?: string;
  LDS?: string;
  RDS?: string;
};

type WorkloadPod = {
  name?: string;
  proxyStatus?: ProxyStatus;
};

const isSyncedOrIgnored = (status: string | undefined): boolean => {
  const s = status?.toLowerCase();
  return s === 'synced' || s === 'ignored';
};

/** CDS may be Stale on ambient/multi-cluster while the waypoint remains usable. */
const isSyncedOrIgnoredOrStale = (status: string | undefined): boolean => {
  const s = status?.toLowerCase();
  return s === 'synced' || s === 'ignored' || s === 'stale';
};

const proxyStatusHealthy = (pod: WorkloadPod): boolean => {
  const ps = pod.proxyStatus;
  return (
    isSyncedOrIgnoredOrStale(ps?.CDS) &&
    isSyncedOrIgnored(ps?.EDS) &&
    isSyncedOrIgnored(ps?.LDS) &&
    isSyncedOrIgnored(ps?.RDS)
  );
};

const sleep = (ms: number): Promise<void> => new Promise(resolve => setTimeout(resolve, ms));

type GraphEdge = {
  data?: { traffic?: { protocol?: string } };
};

export type GraphNode = {
  data?: Record<string, unknown>;
};

/** Query params aligned with waypoint multicluster graph UI (workload + ambient total + waypoints). */
export const waypointVisibleGraphQuery = (namespace: string, graphType = 'workload'): URLSearchParams =>
  new URLSearchParams({
    duration: '300s',
    graphType,
    includeIdleEdges: 'false',
    injectServiceNodes: 'true',
    boxBy: 'cluster,namespace,app',
    waypoints: 'true',
    ambientTraffic: 'total',
    appenders: 'deadNode,istio,serviceEntry,meshCheck,workloadEntry,health,ambient',
    rateGrpc: 'requests',
    rateHttp: 'requests',
    rateTcp: 'sent',
    namespaces: namespace
  });

export const graphHasWaypointInCluster = (
  nodes: GraphNode[],
  workload: string,
  cluster: string,
  namespace?: string
): boolean => {
  const target = workload.toLowerCase();
  return nodes.some(n => {
    const data = n.data ?? {};
    if (data.isBox !== undefined) {
      return false;
    }
    if (data.cluster !== cluster) {
      return false;
    }
    if (data[NodeAttr.isWaypoint] !== true) {
      return false;
    }
    if (namespace && data.namespace !== namespace) {
      return false;
    }
    const candidates = [data.workload, data.app, data.service, data.name].filter(
      (v): v is string => typeof v === 'string'
    );
    return candidates.some(c => {
      const lc = c.toLowerCase();
      return lc === target || lc.startsWith(`${target}-`);
    });
  });
};

/** Poll graph API until each cluster exposes a waypoint workload node (waypoints display on). */
export async function waitForWaypointInGraphClusters(
  request: APIRequestContext,
  namespace: string,
  clusters: string[],
  timeoutMs = 600_000
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastMissing = clusters.join(',');

  while (Date.now() < deadline) {
    let response;
    try {
      response = await request.get(
        kialiUrl(`/api/namespaces/graph?${waypointVisibleGraphQuery(namespace).toString()}`)
      );
    } catch {
      await sleep(5_000);
      continue;
    }
    if (!response.ok()) {
      await sleep(10_000);
      continue;
    }
    const body = (await response.json()) as { elements?: { nodes?: GraphNode[] } };
    const nodes = body.elements?.nodes ?? [];
    const missing = clusters.filter(c => !graphHasWaypointInCluster(nodes, 'waypoint', c, namespace));
    if (missing.length === 0) {
      return;
    }
    lastMissing = missing.join(',');
    await sleep(10_000);
  }

  throw new Error(
    `Waypoint node not found in graph for cluster(s) [${lastMissing}] (namespace=${namespace}) within ${timeoutMs}ms`
  );
}

/**
 * Wait until every mesh-controller Gateway deployment reports healthy proxy status via Kiali API.
 */
export async function waitForAllWaypointsHealthy(request: APIRequestContext, timeoutMs = 600_000): Promise<void> {
  const listed = kubectlExec(
    `kubectl get deployments -A -l gateway.istio.io/managed=istio.io-mesh-controller -o jsonpath='{range .items[*]}{.metadata.name}/{.metadata.namespace} {end}'`
  );
  const waypoints = listed.stdout
    .split(/\s+/)
    .map(s => s.trim())
    .filter(Boolean);

  for (const waypoint of waypoints) {
    const [name, namespace] = waypoint.split('/');
    if (!name || !namespace) {
      continue;
    }
    await waitForHealthyWaypoint(request, namespace, name, timeoutMs);
  }
}

export async function waitForHealthyWaypoint(
  request: APIRequestContext,
  namespace: string,
  name: string,
  timeoutMs = 600_000,
  clusterName?: string
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastSummary = '';
  const qs = new URLSearchParams({
    health: 'true',
    rateInterval: '60s',
    validate: 'true'
  });
  if (clusterName) {
    qs.set('clusterName', clusterName);
  }

  while (Date.now() < deadline) {
    let response;
    try {
      response = await request.get(kialiUrl(`/api/namespaces/${namespace}/workloads/${name}?${qs.toString()}`));
    } catch (err) {
      lastSummary = `request-error=${err instanceof Error ? err.message : String(err)}`;
      await sleep(5_000);
      continue;
    }
    const body = (await response.json().catch(() => ({}))) as { pods?: WorkloadPod[] };
    const pods = Array.isArray(body.pods) ? body.pods : [];
    const proxySummary =
      pods.length > 0
        ? pods
            .slice(0, 3)
            .map(p => {
              const ps = p.proxyStatus ?? {};
              return `${p.name ?? 'pod'}(CDS=${ps.CDS ?? ''},EDS=${ps.EDS ?? ''},LDS=${ps.LDS ?? ''},RDS=${ps.RDS ?? ''})`;
            })
            .join(',')
        : 'no-pods';
    lastSummary = `status=${response.status()} pods=${pods.length} proxy=${proxySummary}`;

    if (response.ok() && pods.length > 0 && pods.every(proxyStatusHealthy)) {
      return;
    }

    await sleep(response.ok() ? 10_000 : 30_000);
  }

  throw new Error(
    `Waypoint not healthy within ${timeoutMs}ms (namespace=${namespace}, name=${name}, cluster=${clusterName ?? ''}, last=${lastSummary})`
  );
}

/** Poll gateway/workload traces until the API returns at least one trace. */
export async function waitForWorkloadTraces(
  request: APIRequestContext,
  namespace: string,
  workload: string,
  timeoutMs = 180_000
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastCount = -1;

  while (Date.now() < deadline) {
    const nowMicros = Date.now() * 1000;
    const qs = new URLSearchParams({
      startMicros: String(nowMicros - 10 * 60 * 1000 * 1000),
      endMicros: String(nowMicros),
      tags: '{}',
      limit: '100'
    });
    let response;
    try {
      response = await request.get(
        kialiUrl(`/api/namespaces/${namespace}/workloads/${workload}/traces?${qs.toString()}`)
      );
    } catch {
      await sleep(5_000);
      continue;
    }
    const body = (await response.json().catch(() => ({}))) as { data?: unknown[] };
    const traces = Array.isArray(body.data) ? body.data : [];
    lastCount = traces.length;
    if (response.ok() && traces.length > 0) {
      return;
    }
    await sleep(10_000);
  }

  throw new Error(`No traces for ${namespace}/${workload} within ${timeoutMs}ms (lastCount=${lastCount})`);
}

/**
 * Label the namespace with istio.io/use-waypoint and wait until Kiali namespaces API reflects it.
 * Install only applies the Gateway CR; enrollment is test-time.
 */
export async function labelNamespaceWithWaypoint(
  request: APIRequestContext,
  namespace: string,
  waypointName = 'waypoint',
  timeoutMs = 300_000
): Promise<void> {
  kubectlExec(`kubectl label namespace ${namespace} istio.io/use-waypoint=${waypointName} --overwrite`, false);

  const deadline = Date.now() + timeoutMs;
  let lastError = '';
  while (Date.now() < deadline) {
    let response;
    try {
      response = await request.get(kialiUrl('/api/namespaces'));
    } catch {
      lastError = 'request failed';
      await sleep(5_000);
      continue;
    }
    if (!response.ok()) {
      // Kiali may briefly error during rollout; retry until the deadline.
      lastError = `GET /api/namespaces returned ${response.status()}`;
      await sleep(10_000);
      continue;
    }
    const namespaces = (await response.json()) as Array<{ name?: string; labels?: Record<string, string> }>;
    const ns = namespaces.find(n => n.name === namespace);
    const labels = ns?.labels ?? {};
    if (Object.values(labels).includes(waypointName) || labels['istio.io/use-waypoint'] === waypointName) {
      return;
    }
    await sleep(10_000);
  }

  throw new Error(
    `Namespace ${namespace} not enrolled with waypoint=${waypointName} within ${timeoutMs}ms (lastError=${lastError || 'label never seen'})`
  );
}

/**
 * Wait until the bookinfo graph API reports enough edges (and HTTP edges) for ambient traffic mode.
 * ambientTraffic: `ztunnel` (L4 readiness) or `waypoint` (L7 readiness).
 */
export async function waitForBookinfoWaypointGraphTraffic(
  request: APIRequestContext,
  ambientTraffic: 'ztunnel' | 'waypoint',
  namespace = 'bookinfo',
  timeoutMs = 600_000
): Promise<void> {
  const minTotalEdges = ambientTraffic === 'waypoint' ? 8 : 9;
  const minHttpEdges = 2;
  const deadline = Date.now() + timeoutMs;
  let lastEdgeCount = -1;
  let lastHttpEdgeCount = -1;
  let lastError = '';

  while (Date.now() < deadline) {
    const qs = new URLSearchParams({
      duration: '300s',
      graphType: 'versionedApp',
      includeIdleEdges: 'false',
      injectServiceNodes: 'true',
      boxBy: 'cluster,namespace,app',
      waypoints: 'false',
      ambientTraffic,
      appenders: 'deadNode,istio,serviceEntry,meshCheck,workloadEntry,health,ambient',
      rateGrpc: 'requests',
      rateHttp: 'requests',
      rateTcp: 'sent',
      namespaces: namespace
    });
    let response;
    try {
      response = await request.get(kialiUrl(`/api/namespaces/graph?${qs.toString()}`));
    } catch {
      lastError = 'request failed';
      await sleep(5_000);
      continue;
    }
    if (!response.ok()) {
      // Kiali may briefly error while the mesh settles; retry until the deadline.
      lastError = `graph request returned ${response.status()}`;
      await sleep(10_000);
      continue;
    }
    const body = (await response.json()) as { elements?: { edges?: GraphEdge[] } };
    const edges = body.elements?.edges ?? [];
    lastEdgeCount = edges.length;
    lastHttpEdgeCount = edges.filter(e => e.data?.traffic?.protocol === 'http').length;

    if (lastEdgeCount >= minTotalEdges && lastHttpEdgeCount >= minHttpEdges) {
      return;
    }
    await sleep(10_000);
  }

  throw new Error(
    `Graph traffic not ready within ${timeoutMs}ms (ambientTraffic=${ambientTraffic}, namespace=${namespace}, edges=${lastEdgeCount}, httpEdges=${lastHttpEdgeCount}, expected>=${minTotalEdges}, expectedHttp>=${minHttpEdges}, lastError=${lastError || 'none'})`
  );
}

/** Background readiness for bookinfo-waypoints L7 / multicluster waypoint scenarios. */
export async function prepareBookinfoWaypointsMulticluster(
  request: APIRequestContext,
  namespace = 'bookinfo-waypoints'
): Promise<void> {
  await waitForHealthyWaypoint(request, namespace, 'waypoint', 600_000, 'east');
  await waitForHealthyWaypoint(request, namespace, 'waypoint', 600_000, 'west');
  await waitForBookinfoWaypointGraphTraffic(request, 'waypoint', namespace);
  await waitForWaypointInGraphClusters(request, namespace, ['east', 'west']);
  // Same conditional as single-cluster waypoint Setup: Istio 1.30 (and some other
  // versions) attribute ambient spans to waypoint.<ns> in Jaeger. Without
  // use_waypoint_name, workload trace queries (e.g. reviews-v1) return empty.
  await waitForWorkloadTraces(request, namespace, 'bookinfo-gateway-istio');
  await enableUseWaypointNameIfNeeded(request, namespace);
}

/** Background readiness used by bookinfo waypoint scenarios. */
export async function prepareBookinfoWaypoint(request: APIRequestContext): Promise<void> {
  await waitForAllWaypointsHealthy(request);
  await waitForWorkloadTraces(request, 'bookinfo', 'bookinfo-gateway-istio');
  await labelNamespaceWithWaypoint(request, 'bookinfo');
  await waitForBookinfoWaypointGraphTraffic(request, 'ztunnel', 'bookinfo');
}

const MYAPP_STABLE_TRACING_NAMESPACE = 'test-ambient-canary-service';

/**
 * Readiness for the myapp stable/canary fixture (#10762). install-myapp-canary-demo.sh
 * enrolls the namespace like install-waypoints.sh; setup only waits for a healthy waypoint.
 * No-op when demo was not installed.
 */
export async function prepareMyappStableServiceTracing(request: APIRequestContext): Promise<void> {
  if (!kubectlNamespaceExists(MYAPP_STABLE_TRACING_NAMESPACE)) {
    return;
  }
  await waitForHealthyWaypoint(request, MYAPP_STABLE_TRACING_NAMESPACE, 'waypoint');
}

const SIDECAR_AMBIENT_SIDECAR_NS = 'test-sidecar';
const SIDECAR_AMBIENT_AMBIENT_NS = 'test-ambient';

type NamespaceListItem = {
  labels?: Record<string, string>;
  name?: string;
};

/**
 * Restore install-sidecars-ambient.sh labels via kubectl (does not depend on Kiali).
 * The "Add to Ambient" UI test mutates test-sidecar; serial retries then see KIA1315/KIA1316
 * (sidecar pods in an ambient-labeled namespace) unless labels are put back.
 */
export function restoreSidecarAmbientDemoNamespaces(): void {
  kubectlExec(`kubectl label namespace ${SIDECAR_AMBIENT_SIDECAR_NS} istio.io/dataplane-mode-`, false);
  kubectlExec(`kubectl label namespace ${SIDECAR_AMBIENT_SIDECAR_NS} istio-injection=enabled --overwrite`, true);
  kubectlExec(`kubectl label namespace ${SIDECAR_AMBIENT_AMBIENT_NS} istio-injection-`, false);
  kubectlExec(
    `kubectl label namespace ${SIDECAR_AMBIENT_AMBIENT_NS} istio.io/dataplane-mode=ambient --overwrite`,
    true
  );
}

const namespaceMatchesSidecarAmbientDemo = (namespaces: NamespaceListItem[]): boolean => {
  const sidecar = namespaces.find(n => n.name === SIDECAR_AMBIENT_SIDECAR_NS);
  const ambient = namespaces.find(n => n.name === SIDECAR_AMBIENT_AMBIENT_NS);
  const sidecarLabels = sidecar?.labels ?? {};
  const ambientLabels = ambient?.labels ?? {};
  return (
    sidecarLabels['istio-injection'] === 'enabled' &&
    sidecarLabels['istio.io/dataplane-mode'] !== 'ambient' &&
    ambientLabels['istio.io/dataplane-mode'] === 'ambient'
  );
};

/**
 * Ensure demo namespaces match install-sidecars-ambient.sh, then wait until Kiali reflects that.
 * Restarts test-sidecar curl-client when ambient pollution was present so pods leave dual mode.
 */
export async function ensureSidecarAmbientDemoNamespaces(
  request: APIRequestContext,
  timeoutMs = 180_000
): Promise<void> {
  const before = kubectlExec(
    `kubectl get namespace ${SIDECAR_AMBIENT_SIDECAR_NS} -o jsonpath='{.metadata.labels.istio\\.io/dataplane-mode}'`,
    false
  );
  const hadAmbientOnSidecar = before.stdout.trim() === 'ambient';

  restoreSidecarAmbientDemoNamespaces();

  if (hadAmbientOnSidecar) {
    kubectlExec(`kubectl rollout restart deployment/curl-client -n ${SIDECAR_AMBIENT_SIDECAR_NS}`, true);
    kubectlExec(`kubectl rollout status deployment/curl-client -n ${SIDECAR_AMBIENT_SIDECAR_NS} --timeout=120s`, true);
  }

  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    let response;
    try {
      response = await request.get(kialiUrl('/api/namespaces'));
    } catch {
      await sleep(5_000);
      continue;
    }
    if (!response.ok()) {
      await sleep(5_000);
      continue;
    }
    const namespaces = (await response.json()) as NamespaceListItem[];
    if (namespaceMatchesSidecarAmbientDemo(namespaces)) {
      return;
    }
    await sleep(5_000);
  }

  throw new Error(
    `Sidecar/ambient demo namespaces not restored in Kiali within ${timeoutMs}ms ` +
      `(expected ${SIDECAR_AMBIENT_SIDECAR_NS}: istio-injection=enabled, ` +
      `${SIDECAR_AMBIENT_AMBIENT_NS}: istio.io/dataplane-mode=ambient)`
  );
}

/**
 * Ambient→sidecar HTTP dest-reporter can stick with source_workload=unknown if HBONE
 * opens before ztunnel/sidecar have peer metadata (typical right after a fresh Sail
 * install). Restarting on a warm mesh opens new connections with curl-client labels.
 */
export function restartSidecarAmbientDemoWorkloads(): void {
  for (const ns of [SIDECAR_AMBIENT_SIDECAR_NS, SIDECAR_AMBIENT_AMBIENT_NS]) {
    kubectlExec(`kubectl rollout restart deployment -n ${ns}`, true);
    kubectlExec(`kubectl rollout status deployment -n ${ns} --timeout=120s`, true);
  }
}

/**
 * Wait until test-ambient + test-sidecar graph has enough HTTP and total edges
 * (sidecar↔ambient traffic scenarios).
 */
export async function waitForSidecarAmbientGraphTraffic(
  request: APIRequestContext,
  timeoutMs = 900_000
): Promise<void> {
  const targetNamespace = 'test-ambient,test-sidecar';
  const minHttpEdges = 4;
  const minTotalEdges = 8;
  const deadline = Date.now() + timeoutMs;
  let lastEdgeCount = -1;
  let lastHttpEdgeCount = -1;
  let lastError = '';

  while (Date.now() < deadline) {
    const qs = new URLSearchParams({
      duration: '600s',
      graphType: 'versionedApp',
      includeIdleEdges: 'false',
      injectServiceNodes: 'true',
      boxBy: 'cluster,namespace,app',
      waypoints: 'false',
      ambientTraffic: 'total',
      appenders: 'deadNode,istio,serviceEntry,meshCheck,workloadEntry,health,ambient',
      rateGrpc: 'requests',
      rateHttp: 'requests',
      rateTcp: 'sent',
      namespaces: targetNamespace
    });
    let response;
    try {
      response = await request.get(kialiUrl(`/api/namespaces/graph?${qs.toString()}`));
    } catch {
      lastError = 'request failed';
      await sleep(5_000);
      continue;
    }
    if (!response.ok()) {
      // Kiali may briefly error while the mesh settles; retry until the deadline.
      lastError = `graph request returned ${response.status()}`;
      await sleep(10_000);
      continue;
    }
    const body = (await response.json()) as { elements?: { edges?: GraphEdge[] } };
    const edges = body.elements?.edges ?? [];
    lastEdgeCount = edges.length;
    lastHttpEdgeCount = edges.filter(e => e.data?.traffic?.protocol === 'http').length;
    if (lastHttpEdgeCount >= minHttpEdges && lastEdgeCount >= minTotalEdges) {
      return;
    }
    await sleep(10_000);
  }

  throw new Error(
    `Sidecar ambient graph not ready within ${timeoutMs}ms (edges=${lastEdgeCount}, httpEdges=${lastHttpEdgeCount}, lastError=${lastError || 'none'})`
  );
}

type TraceProcess = { serviceName?: string };
type TraceItem = { processes?: Record<string, TraceProcess>; traceID?: string };

/**
 * If gateway traces include a waypoint.* process name, enable tracing.use_waypoint_name
 * and restart Kiali (same conditional as the Setup scenario).
 */
const isUseWaypointNameEnabled = (): boolean => {
  const info = discoverKialiRuntimeInfo();
  const cm = kubectlExec(
    `kubectl get configmap ${info.configMapName} -n ${info.namespace} -o jsonpath="{.data.config\\\\.yaml}"`,
    false
  );
  if (/use_waypoint_name:\s*true/.test(cm.stdout)) {
    return true;
  }
  const primaryResource = kubectlExec(
    `kubectl get deployment/${info.deploymentName} -n ${info.namespace} -o jsonpath="{.metadata.annotations.operator-sdk\\/primary-resource}"`,
    false
  ).stdout.trim();
  if (!primaryResource) {
    return false;
  }
  const [crNamespace, crName] = primaryResource.split('/');
  const crVal = kubectlExec(
    `kubectl get kiali ${crName} -n ${crNamespace} -o jsonpath="{.spec.external_services.tracing.use_waypoint_name}"`,
    false
  ).stdout.trim();
  return crVal === 'true';
};

export async function enableUseWaypointNameIfNeeded(request: APIRequestContext, namespace = 'bookinfo'): Promise<void> {
  if (isUseWaypointNameEnabled()) {
    return;
  }

  const nowMicros = Date.now() * 1000;
  const qs = new URLSearchParams({
    startMicros: String(nowMicros - 10 * 60 * 1000 * 1000),
    endMicros: String(nowMicros),
    tags: '{}',
    limit: '20'
  });
  let response;
  try {
    response = await request.get(
      kialiUrl(`/api/namespaces/${namespace}/workloads/bookinfo-gateway-istio/traces?${qs.toString()}`)
    );
  } catch {
    return;
  }
  if (!response.ok()) {
    return;
  }
  const body = (await response.json()) as { data?: TraceItem[] };
  const traces = body.data ?? [];
  const serviceNames = new Set<string>();
  for (const trace of traces) {
    for (const proc of Object.values(trace.processes ?? {})) {
      if (proc.serviceName) {
        serviceNames.add(proc.serviceName);
      }
    }
  }
  if (![...serviceNames].some(name => name.startsWith('waypoint.'))) {
    return;
  }

  const info = discoverKialiRuntimeInfo();
  const primaryResource = kubectlExec(
    `kubectl get deployment/${info.deploymentName} -n ${info.namespace} -o jsonpath="{.metadata.annotations.operator-sdk\\/primary-resource}"`
  ).stdout.trim();

  if (primaryResource) {
    const [crNamespace, crName] = primaryResource.split('/');
    const patchJson = JSON.stringify({
      spec: { external_services: { tracing: { use_waypoint_name: true } } }
    });
    kubectlExec(`kubectl patch kiali ${crName} -n ${crNamespace} --type merge -p '${patchJson}'`, true);
  } else {
    const tmp = '/tmp/kiali-config-waypoint.yaml';
    kubectlExec(
      `kubectl get configmap ${info.configMapName} -n ${info.namespace} -o jsonpath="{.data.config\\\\.yaml}" > ${tmp}`,
      true
    );
    kubectlExec(`yq -i '.external_services.tracing.use_waypoint_name = true' ${tmp}`, true);
    kubectlExec(
      `kubectl create configmap ${info.configMapName} -n ${info.namespace} --from-file=config.yaml=${tmp} -o yaml --dry-run=client | kubectl apply -f -`,
      true
    );
  }

  kubectlExec(
    `kubectl rollout restart deployment/${info.deploymentName} -n ${info.namespace} && kubectl rollout status deployment/${info.deploymentName} -n ${info.namespace} --timeout=240s`,
    true
  );

  // The early returns above (no traces / no waypoint service names / API error) are intentional
  // "not needed here" gates for suites without tracing. Only a failed rollout must fail loudly:
  // a swallowed failure surfaces later as confusing "no traces" test failures.
  const deadline = Date.now() + 180_000;
  while (Date.now() < deadline) {
    try {
      const ready = await request.get(kialiUrl('/api'));
      if (ready.ok()) {
        return;
      }
    } catch {
      // Rollout can leave MetalLB ingress unreachable for a few seconds.
    }
    await sleep(5_000);
  }
  throw new Error('Kiali did not come back within 180s after use_waypoint_name rollout');
}

type WorkloadHealthBody = {
  health?: {
    status?: { status?: string };
    workloadStatus?: { availableReplicas?: number; desiredReplicas?: number };
  };
};

/**
 * Locate the ztunnel DaemonSet via its details API. Sail installs it in `ztunnel`;
 * some meshes keep it in `istio-system`. Do not scan every namespace list — those
 * list calls 404 for namespaces Kiali does not serve as workloads, and the ztunnel
 * namespace may be absent from `/api/namespaces`.
 */
export async function resolveZtunnelWorkload(
  request: APIRequestContext,
  timeoutMs = 90_000
): Promise<{ namespace: string; name: string }> {
  const candidates = [
    { namespace: 'ztunnel', name: 'ztunnel' },
    { namespace: 'istio-system', name: 'ztunnel' }
  ];
  const deadline = Date.now() + timeoutMs;
  let last = 'no poll yet';

  while (Date.now() < deadline) {
    for (const candidate of candidates) {
      let response;
      try {
        response = await request.get(
          kialiUrl(`/api/namespaces/${candidate.namespace}/workloads/${candidate.name}?health=true`)
        );
      } catch (error) {
        last = `${candidate.namespace}/${candidate.name} error=${error instanceof Error ? error.message : String(error)}`;
        continue;
      }
      last = `${candidate.namespace}/${candidate.name} HTTP ${response.status()}`;
      if (response.ok()) {
        return candidate;
      }
    }
    await sleep(5_000);
  }

  throw new Error(`ztunnel workload not found via Kiali API within ${timeoutMs}ms (${last})`);
}

/**
 * Wait until Kiali can serve the ztunnel workload (not 404) and pods are ready.
 * Workload health may be NA when there is no HTTP traffic.
 */
export async function waitForZtunnelWorkloadReady(
  request: APIRequestContext,
  timeoutMs = 90_000
): Promise<{ namespace: string; name: string }> {
  const located = await resolveZtunnelWorkload(request, timeoutMs);
  const deadline = Date.now() + timeoutMs;
  let last = `namespace=${located.namespace}`;

  while (Date.now() < deadline) {
    let response;
    try {
      response = await request.get(
        kialiUrl(`/api/namespaces/${located.namespace}/workloads/${located.name}?health=true`)
      );
    } catch (error) {
      last = `detail-error=${error instanceof Error ? error.message : String(error)}`;
      await sleep(5_000);
      continue;
    }
    const body = (await response.json().catch(() => ({}))) as WorkloadHealthBody;
    const status = body.health?.status?.status;
    const available = body.health?.workloadStatus?.availableReplicas ?? 0;
    const desired = body.health?.workloadStatus?.desiredReplicas ?? 0;
    last = `HTTP ${response.status()} health=${status ?? 'unknown'} replicas=${available}/${desired}`;
    if (response.ok() && (status === 'Healthy' || (available > 0 && (desired === 0 || available >= desired)))) {
      return located;
    }
    await sleep(5_000);
  }

  throw new Error(`Timeout waiting for ztunnel ${located.namespace}/${located.name} to be ready. Last: ${last}`);
}
