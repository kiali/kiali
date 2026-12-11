import { execSync } from 'child_process';

import { withDemoAppLock } from './demoApps';
import { kubectlDelete, kubectlExec, kubectlHasNamespace, KUBECTL_TIMEOUT, runKubectl } from './kubectl';
import { withSetupTime } from './workerLock';

function labelsStringToJson(labelsString: string): string {
  if (labelsString.length === 0) {
    return '{}';
  }

  const labelsJson = labelsString
    .split(',')
    .map(lbl => {
      const [key, value] = lbl.split('=');
      return `"${key}": "${value}"`;
    })
    .join(',');

  return `{${labelsJson}}`;
}

function kubectlApplyManifest(manifest: string): void {
  execSync('kubectl apply -f - --request-timeout=30s', {
    input: manifest,
    encoding: 'utf-8',
    timeout: KUBECTL_TIMEOUT,
    killSignal: 'SIGKILL'
  });
}

function waitForResourceDeleted(getCommand: string, timeoutMs = 30_000): void {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (kubectlExec(getCommand).exitCode !== 0) {
      return;
    }
    kubectlExec('sleep 0.5');
  }
  throw new Error(`Timed out waiting for resource deletion: ${getCommand}`);
}

function waitForIstioConfig(kind: string, name: string, namespace: string, timeoutMs = 30_000): void {
  const getCommand = `kubectl get ${kind} ${name} -n ${namespace}`;
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (kubectlExec(getCommand).exitCode === 0) {
      return;
    }
    kubectlExec('sleep 0.5');
  }
  throw new Error(`Timed out waiting for ${kind} ${namespace}/${name}`);
}

export function deleteIstioConfig(kind: string, name: string, namespace: string): void {
  kubectlDelete(`${kind} ${name} -n ${namespace}`);
}

export function deleteIstioGateway(name: string, namespace: string): void {
  kubectlDelete(`gateway.networking.istio.io ${name} -n ${namespace}`);
}

export function applyAuthorizationPolicy(name: string, namespace: string): void {
  deleteIstioConfig('AuthorizationPolicy', name, namespace);
  kubectlApplyManifest(`{
    "apiVersion": "security.istio.io/v1",
    "kind": "AuthorizationPolicy",
    "metadata": {
        "name": "${name}",
        "namespace": "${namespace}"
    }
}`);
}

export function patchAuthorizationPolicyFromSourceNamespace(
  name: string,
  namespace: string,
  sourceNamespace: string
): void {
  kubectlExec(
    `kubectl patch AuthorizationPolicy ${name} -n ${namespace} --type=merge -p '{"spec":{"rules":[{"from":[{"source": {"namespaces":["${sourceNamespace}"]}}]}]}}'`,
    true
  );
  waitForIstioConfig('AuthorizationPolicy', name, namespace);
}

export function patchAuthorizationPolicyFromSourcePrincipal(name: string, namespace: string, principal: string): void {
  kubectlExec(
    `kubectl patch AuthorizationPolicy ${name} -n ${namespace} --type=merge -p '{"spec":{"rules":[{"from":[{"source": {"principals":["${principal}"]}}]}]}}'`,
    true
  );
}

export function patchAuthorizationPolicyToOperationMethod(name: string, namespace: string, method: string): void {
  kubectlExec(
    `kubectl patch AuthorizationPolicy ${name} -n ${namespace} --type=merge -p '{"spec":{"rules":[{"to":[{"operation": {"methods":["${method}"]}}]}]}}'`,
    true
  );
}

export function patchAuthorizationPolicyToOperationHost(name: string, namespace: string, host: string): void {
  kubectlExec(
    `kubectl patch AuthorizationPolicy ${name} -n ${namespace} --type=merge -p '{"spec":{"rules":[{"to":[{"operation": {"hosts":["${host}"]}}]}]}}'`,
    true
  );
}

export function applyDestinationRule(name: string, namespace: string, host: string): void {
  deleteIstioConfig('DestinationRule', name, namespace);
  kubectlApplyManifest(`{
    "apiVersion": "networking.istio.io/v1",
    "kind": "DestinationRule",
    "metadata": {
        "name": "${name}",
        "namespace": "${namespace}"
    },
    "spec": {
      "host": "${host}"
    }
}`);
  waitForIstioConfig('DestinationRule', name, namespace);
}

export function patchDestinationRuleSubset(name: string, namespace: string, subset: string, labels: string): void {
  kubectlExec(
    `kubectl patch DestinationRule ${name} -n ${namespace} --type=merge -p '{"spec":{"subsets":[ {"name":"${subset}", "labels": ${labelsStringToJson(labels)} }]}}'`,
    true
  );
}

export function patchDestinationRuleEnableMtls(name: string, namespace: string): void {
  kubectlExec(
    `kubectl patch DestinationRule ${name} -n ${namespace} --type=merge -p '{"spec":{"trafficPolicy":{"tls": {"mode": "ISTIO_MUTUAL"}} }}'`,
    true
  );
  waitForIstioConfig('DestinationRule', name, namespace);
}

export function patchDestinationRuleDisableMtls(name: string, namespace: string): void {
  kubectlExec(
    `kubectl patch DestinationRule ${name} -n ${namespace} --type=merge -p '{"spec":{"trafficPolicy":{"tls": {"mode": "DISABLE"}} }}'`,
    true
  );
  waitForIstioConfig('DestinationRule', name, namespace);
}

export function applyVirtualService(name: string, namespace: string, routeName: string, routeHost: string): void {
  deleteIstioConfig('VirtualService', name, namespace);
  kubectlApplyManifest(`{
    "apiVersion": "networking.istio.io/v1",
    "kind": "VirtualService",
    "metadata": {
      "name": "${name}",
      "namespace": "${namespace}"
    },
    "spec": {
      "http": [
        {
          "name": "${routeName}",
          "route": [
            {
              "destination": {
                "host": "${routeHost}"
              }
            }
         ]
        }
      ]
    }
}`);
}

export function applyVirtualServiceWithSubset(
  name: string,
  namespace: string,
  routeName: string,
  routeHost: string,
  subset: string
): void {
  applyVirtualService(name, namespace, routeName, routeHost);
  kubectlExec(
    `kubectl patch VirtualService ${name} -n ${namespace} --type=json -p '[{"op": "add", "path": "/spec/http/0/route/0/destination/subset", "value": "${subset}"}]'`,
    true
  );
}

export function patchVirtualServiceHosts(name: string, namespace: string, hosts: string): void {
  const hostsJson = hosts
    .split(',')
    .map(h => `"${h}"`)
    .join(',');
  kubectlExec(
    `kubectl patch VirtualService ${name} -n ${namespace} --type=merge -p '{"spec":{"hosts": [${hostsJson}]}}'`,
    true
  );
}

export function patchVirtualServiceGateways(name: string, namespace: string, gateway: string): void {
  kubectlExec(
    `kubectl patch VirtualService ${name} -n ${namespace} --type=json -p '[{"op": "add", "path": "/spec/gateways", "value": ["${gateway}"]}]'`,
    true
  );
}

export function patchVirtualServiceRouteWeight(name: string, namespace: string, weight: number): void {
  kubectlExec(
    `kubectl patch VirtualService ${name} -n ${namespace} --type=json -p '[{"op": "add", "path": "/spec/http/0/route/0/weight", "value": ${weight}}]'`,
    true
  );
}

export function patchVirtualServiceAdditionalDestination(
  name: string,
  namespace: string,
  host: string,
  subset: string,
  weight: number
): void {
  kubectlExec(
    `kubectl patch VirtualService ${name} -n ${namespace} --type=json -p '[{"op": "add", "path": "/spec/http/0/route/-", "value": {"weight": ${weight}, "destination":{"host": "${host}", "subset": "${subset}"}} }]'`,
    true
  );
}

export function applyPeerAuthentication(name: string, namespace: string): void {
  deleteIstioConfig('PeerAuthentication', name, namespace);
  kubectlApplyManifest(`{
    "apiVersion": "security.istio.io/v1",
    "kind": "PeerAuthentication",
    "metadata": {
        "name": "${name}",
        "namespace": "${namespace}"
    }
}`);
  waitForIstioConfig('PeerAuthentication', name, namespace);
}

export function patchPeerAuthenticationMtlsMode(name: string, namespace: string, mtlsMode: string): void {
  kubectlExec(
    `kubectl patch PeerAuthentication ${name} -n ${namespace} --type=merge -p '{"spec":{"mtls":{"mode": "${mtlsMode}"}}}'`,
    true
  );
  waitForIstioConfig('PeerAuthentication', name, namespace);
}

export function applyIstioGateway(
  name: string,
  namespace: string,
  hosts: string,
  port: number,
  labelsString: string
): void {
  deleteIstioGateway(name, namespace);
  const hostsJson = hosts
    .split(',')
    .map(h => `"${h}"`)
    .join(',');
  kubectlApplyManifest(`{
      "apiVersion": "networking.istio.io/v1",
      "kind": "Gateway",
      "metadata": {
        "name": "${name}",
        "namespace": "${namespace}"
      },
      "spec": {
        "selector": ${labelsStringToJson(labelsString)},
        "servers": [
          {
            "port": {
              "number": ${port},
              "protocol": "HTTP",
              "name": "HTTP"
            },
            "hosts": [${hostsJson}]
          }
        ]
      }
}`);
  waitForIstioConfig('gateway.networking.istio.io', name, namespace);
}

export function applySidecar(name: string, namespace: string, hosts: string): void {
  deleteIstioConfig('Sidecar', name, namespace);
  const hostsJson = hosts
    .split(',')
    .map(h => `"${h}"`)
    .join(',');
  kubectlApplyManifest(`{
      "apiVersion": "networking.istio.io/v1",
      "kind": "Sidecar",
      "metadata": {
        "name": "${name}",
        "namespace": "${namespace}"
      },
      "spec": {
        "egress": [
          { "hosts": [${hostsJson}] }
        ]
      }
}`);
  waitForIstioConfig('Sidecar', name, namespace);
}

export function patchSidecarWorkloadSelector(name: string, namespace: string, labelsString: string): void {
  kubectlExec(
    `kubectl patch Sidecar ${name} -n ${namespace} --type=merge -p '{"spec":{"workloadSelector":{"labels": ${labelsStringToJson(labelsString)}}}}'`,
    true
  );
}

export function applyK8sGateway(
  name: string,
  namespace: string,
  hostname: string,
  protocol: string,
  port: string,
  gatewayClassName: string
): void {
  kubectlApplyManifest(`{
        "kind": "Gateway",
        "apiVersion": "gateway.networking.k8s.io/v1",
        "metadata": {
          "name": "${name}",
          "namespace": "${namespace}",
          "labels": {},
          "annotations": {}
        },
        "spec": {
          "gatewayClassName": "${gatewayClassName}",
          "listeners": [
            {
              "name": "foo",
              "port": ${port},
              "protocol": "${protocol}",
              "hostname": "${hostname}",
              "allowedRoutes": {
                "namespaces": {
                  "from": "All",
                  "selector": {
                    "matchLabels": {}
                  }
                }
              }
            }
          ],
          "addresses": []
        }
      }`);
}

export function patchK8sGatewayAddress(name: string, namespace: string, type: string, value: string): void {
  kubectlExec(
    `kubectl patch Gateway ${name} -n ${namespace} --type=merge -p '{"spec":{"addresses":[{"type": "${type}","value":"${value}"}]}}'`,
    true
  );
}

export function applyK8sReferenceGrant(name: string, namespace: string, fromNamespace: string): void {
  kubectlApplyManifest(`{
  "kind": "ReferenceGrant",
  "apiVersion": "gateway.networking.k8s.io/v1beta1",
  "metadata": {
    "name": "${name}",
    "namespace": "${namespace}",
    "labels": {},
    "annotations": {}
  },
  "spec": {
    "from": [
      {
        "kind": "HTTPRoute",
        "group": "gateway.networking.k8s.io",
        "namespace": "${fromNamespace}"
      }
    ],
    "to": [
      {
        "kind": "Service",
        "group": ""
      }
    ]
  }
}`);
}

const SLEEP_MTLS_TEST_DR_NAMES = ['disable-mtls-kia0207', 'enable-mtls-kia0505'];
const ISTIO_SYSTEM_MTLS_TEST_DR_NAMES = ['disable-mtls-kia0208', 'enable-mtls-kia0506'];

/** KIA0207 and KIA0505 share PeerAuthentication/default and ns-wide DRs on sleep — clean between serial runs. */
export function cleanSleepMtlsTestResources(): void {
  const cleanupTimeoutMs = 10_000;
  for (const drName of [...SLEEP_MTLS_TEST_DR_NAMES, ...ISTIO_SYSTEM_MTLS_TEST_DR_NAMES]) {
    kubectlDelete(`DestinationRule ${drName} -n sleep`);
    waitForResourceDeleted(`kubectl get DestinationRule ${drName} -n sleep`, cleanupTimeoutMs);
  }
  kubectlDelete('PeerAuthentication default -n sleep');
  waitForResourceDeleted('kubectl get PeerAuthentication default -n sleep', cleanupTimeoutMs);
}

const ISTIO_SYSTEM_MESH_CLEANUP_TIMEOUT_MS = 10_000;

/** Delete istio-system mesh resources left by mTLS / Sidecar scenarios (no alpha/beta rollout). */
export function cleanIstioSystemMeshResources(): void {
  kubectlDelete('PeerAuthentication default -n istio-system');
  kubectlDelete('Sidecar default -n istio-system');
  waitForResourceDeleted(
    'kubectl get PeerAuthentication default -n istio-system',
    ISTIO_SYSTEM_MESH_CLEANUP_TIMEOUT_MS
  );
  waitForResourceDeleted('kubectl get Sidecar default -n istio-system', ISTIO_SYSTEM_MESH_CLEANUP_TIMEOUT_MS);
}

/** Alpha/beta Envoy reload during istio-system cleanup (post mTLS mutation). */
export async function restartAlphaBetaEnvoyConfig(): Promise<void> {
  await withDemoAppLock('error-rates', async () => {
    const rolloutTimeout = 125_000;
    await withSetupTime(3 * KUBECTL_TIMEOUT + rolloutTimeout, async () => {
      const results = await Promise.allSettled(
        ['alpha', 'beta'].map(async namespace => {
          if (!(await kubectlHasNamespace(namespace))) {
            return;
          }
          const output = await runKubectl(['get', 'deployments', '-n', namespace, '-o', 'name']);
          const deployments = output.split(/\s+/).filter(Boolean);
          if (!deployments.length) {
            return;
          }
          await runKubectl(['rollout', 'restart', ...deployments, '-n', namespace]);
          await runKubectl(['rollout', 'status', ...deployments, '-n', namespace, '--timeout=120s'], rolloutTimeout);
        })
      );
      const failures = results.filter(result => result.status === 'rejected').map(result => result.reason);
      if (failures.length) {
        throw new AggregateError(failures, `Could not restart every Error Rates deployment: ${failures.join(', ')}`);
      }
    });
  });
}

/** Full istio-system cleanup including alpha/beta rollout. */
export async function cleanIstioSystemTestResources(): Promise<void> {
  cleanIstioSystemMeshResources();
  await restartAlphaBetaEnvoyConfig();
}

/** KIA0104 and similar scenarios delete VirtualService/bookinfo; restore sample networking once. */
export async function restoreBookinfoNetworking(): Promise<void> {
  kubectlExec(
    'sh -c \'ISTIO_DIR=$(ls -dt1 ../_output/istio-* 2>/dev/null | head -n1); [ -z "$ISTIO_DIR" ] && exit 0; NET="$ISTIO_DIR/samples/bookinfo/networking/bookinfo-gateway.yaml"; [ -f "$NET" ] || exit 0; kubectl apply -n bookinfo -f "$NET"\'',
    false
  );
  await cleanIstioSystemTestResources();
}
