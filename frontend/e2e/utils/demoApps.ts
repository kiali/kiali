import { execFileSync, execSync } from 'child_process';
import path from 'path';
import { fileURLToPath } from 'url';
import { expect } from '@playwright/test';
import { kubectlScale, kubectlScaleDeployment } from './kubectl';
import { withSetupTime, withWorkerLock } from './workerLock';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(__dirname, '../../..');
const HACK_ISTIO = path.join(REPO_ROOT, 'hack/istio');

export type DemoApp = 'bookinfo' | 'error-rates' | 'sleep' | 'loggers';

type DemoAppConfig = {
  namespace: string;
  optionalNamespace?: string;
  workloads: string[];
  installArgs: string[];
};

// The first workload identifies an existing installation during suite setup.
const DEMO_APP_CONFIG: Record<DemoApp, DemoAppConfig> = {
  bookinfo: {
    namespace: 'bookinfo',
    workloads: [
      'deployment/productpage-v1',
      'deployment/details-v1',
      'deployment/ratings-v1',
      'deployment/reviews-v1',
      'deployment/reviews-v2',
      'deployment/reviews-v3',
      'replicaset/kiali-traffic-generator'
    ],
    installArgs: ['-tg', '-in', 'istio-system']
  },
  'error-rates': {
    namespace: 'alpha',
    optionalNamespace: 'beta',
    workloads: [
      'deployment/a-client',
      'deployment/b-client',
      'deployment/c-client',
      'deployment/d-client',
      'deployment/e-client',
      'deployment/f-client',
      'deployment/v-server',
      'deployment/w-server',
      'deployment/x-server',
      'deployment/y-server',
      'deployment/z-server'
    ],
    installArgs: ['-in', 'istio-system']
  },
  sleep: { namespace: 'sleep', workloads: ['deployment/sleep'], installArgs: [] },
  loggers: { namespace: 'loggers', workloads: ['deployment/custom-logger', 'deployment/json-logger'], installArgs: [] }
};

function isOpenShift(): boolean {
  try {
    execSync('kubectl api-versions | grep --quiet "route.openshift.io"', { stdio: 'ignore' });
    return true;
  } catch {
    return false;
  }
}

function mapProcessArch(): string {
  return process.arch === 'x64' ? 'amd64' : process.arch;
}

/** Resolve worker-node arch for demo image selection. Retries under API load; falls back to process.arch. */
function getNodeArchitecture(): string {
  const script = path.join(HACK_ISTIO, 'demos/get-node-architecture.sh');
  const deadline = Date.now() + 60_000;
  let lastErr: unknown;

  while (Date.now() < deadline) {
    try {
      const arch = execSync(script, { cwd: REPO_ROOT, encoding: 'utf8' }).trim();
      if (arch) {
        return arch;
      }
    } catch (e) {
      // kubectl can miss worker-node labels while the API is busy with parallel installs
      lastErr = e;
    }
    Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1_000);
  }

  const fallback = mapProcessArch();
  const detail = lastErr instanceof Error ? ` (last attempt: ${lastErr.message})` : '';
  console.warn(`Could not detect node architecture via kubectl${detail}; falling back to ${fallback}`);
  return fallback;
}

function hasKialiCr(): boolean {
  try {
    execSync('kubectl get crd kialis.kiali.io', { stdio: 'ignore' });
    const names = execSync('kubectl get kiali --all-namespaces -o name', {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore']
    }).trim();
    return names.length > 0;
  } catch {
    return false;
  }
}

const READY_TIMEOUT = 120_000;
const INSTALL_LOCK_TIMEOUT = 20 * 60_000;

function kubectlGet(...args: string[]): string {
  return execFileSync('kubectl', ['get', ...args, '--request-timeout=30s'], {
    encoding: 'utf8',
    timeout: 35_000,
    maxBuffer: 16 * 1024 * 1024
  }).trim();
}

function demoNamespaces(config: DemoAppConfig): string[] {
  const { namespace, optionalNamespace } = config;
  return optionalNamespace && kubectlGet('namespace', optionalNamespace, '--ignore-not-found', '-o', 'name')
    ? [namespace, optionalNamespace]
    : [namespace];
}

function installDemoApp(demoapp: DemoApp): void {
  const config = DEMO_APP_CONFIG[demoapp];
  const client = isOpenShift() ? [] : ['-c', 'kubectl'];
  execFileSync(
    path.join(HACK_ISTIO, `install-${demoapp}-demo.sh`),
    [...client, ...config.installArgs, '-a', getNodeArchitecture()],
    { cwd: REPO_ROOT, stdio: 'inherit', timeout: 300_000 }
  );
  if (hasKialiCr()) {
    for (const namespace of demoNamespaces(config)) {
      execFileSync(path.join(HACK_ISTIO, 'wait-for-namespace.sh'), ['-n', namespace], {
        cwd: REPO_ROOT,
        stdio: 'inherit',
        timeout: 400_000
      });
    }
  }
}

type Workload = {
  kind: string;
  metadata: { generation: number; name: string };
  spec: { replicas: number };
  status?: { observedGeneration?: number; readyReplicas?: number; replicas?: number; updatedReplicas?: number };
};

async function checkDemoAppStatus(demoapp: DemoApp): Promise<void> {
  const config = DEMO_APP_CONFIG[demoapp];
  const namespaces = demoNamespaces(config);
  const kinds = [...new Set(config.workloads.map(resource => resource.split('/')[0]))].join(',');
  await expect
    .poll(
      () => {
        const pending: string[] = [];
        for (const namespace of namespaces) {
          const { items }: { items: Workload[] } = JSON.parse(kubectlGet(kinds, '-n', namespace, '-o', 'json'));
          const workloads = new Map(items.map(item => [`${item.kind.toLowerCase()}/${item.metadata.name}`, item]));
          for (const resource of config.workloads) {
            const workload = workloads.get(resource);
            const label = `${demoapp} demo (${namespace}/${resource})`;
            if (!workload) {
              throw new Error(`Required ${label} is missing`);
            }
            const { spec, status } = workload;
            if (spec.replicas === 0) {
              throw new Error(`Required ${label} is scaled to zero`);
            }
            if (
              status?.observedGeneration !== workload.metadata.generation ||
              status?.readyReplicas !== spec.replicas ||
              status?.replicas !== spec.replicas ||
              (workload.kind === 'Deployment' && status?.updatedReplicas !== spec.replicas)
            ) {
              pending.push(`${label}: ${status?.readyReplicas ?? 0}/${spec.replicas} replicas ready`);
            }
          }
        }
        return pending;
      },
      { timeout: READY_TIMEOUT, message: `Waiting for the ${demoapp} demo to be ready` }
    )
    .toEqual([]);
}

// Cleanup may restart an optional demo in a suite that does not require it to be installed.
export function withDemoAppLock(demoapp: DemoApp, use: () => Promise<void>, timeout = 5 * 60_000): Promise<void> {
  return withWorkerLock(`demo-${demoapp}`, use, timeout);
}

/** Install a missing demo before dependent projects start. Installers share Istio assets and the OpenShift project. */
export async function prepareDemoApp(demoapp: DemoApp): Promise<void> {
  const config = DEMO_APP_CONFIG[demoapp];
  await withDemoAppLock(
    demoapp,
    async () => {
      if (!kubectlGet(config.workloads[0], '-n', config.namespace, '--ignore-not-found', '-o', 'name')) {
        await withWorkerLock('demo-installer', async () => installDemoApp(demoapp), INSTALL_LOCK_TIMEOUT);
      }
      await checkDemoAppStatus(demoapp);
    },
    INSTALL_LOCK_TIMEOUT
  );
}

/** Hold the demo's lock through the readiness check and any use that needs stable replicas. */
export async function ensureDemoApp(demoapp: DemoApp, use?: () => Promise<void>): Promise<void> {
  await withDemoAppLock(demoapp, async () => {
    await withSetupTime(READY_TIMEOUT + 35_000, () => checkDemoAppStatus(demoapp));
    await use?.();
  });
}

export type DemoDeployment = { deployment: string; namespace: string };
export type DemoDeploymentTarget = { app: DemoApp } & Partial<DemoDeployment>;

export async function withScaledDownDemoDeployment(
  target: DemoDeploymentTarget,
  use: (deployment: DemoDeployment) => Promise<void>
): Promise<void> {
  const config = DEMO_APP_CONFIG[target.app];
  const namespace = target.namespace ?? config.namespace;
  const deployments = config.workloads
    .filter(resource => resource.startsWith('deployment/'))
    .map(resource => resource.slice('deployment/'.length));
  if (!target.deployment && deployments.length !== 1) {
    throw new Error(`Choose a deployment for the ${target.app} demo from ${deployments.join(', ')}`);
  }
  const deployment = target.deployment ?? deployments[0];
  const resource = `deployment/${deployment}`;
  if (![config.namespace, config.optionalNamespace].includes(namespace) || !deployments.includes(deployment)) {
    throw new Error(`${namespace}/${resource} is outside the ${target.app} demo`);
  }
  await ensureDemoApp(target.app, async () => {
    const replicas = Number(kubectlGet(resource, '-n', namespace, '-o', 'jsonpath={.spec.replicas}'));
    if (!Number.isSafeInteger(replicas) || replicas < 1) {
      throw new Error(`Expected a positive replica count for ${namespace}/${resource}`);
    }
    try {
      kubectlScale(namespace, deployment, 0);
      await use({ deployment, namespace });
    } finally {
      kubectlScaleDeployment(namespace, deployment, replicas);
    }
  });
}
