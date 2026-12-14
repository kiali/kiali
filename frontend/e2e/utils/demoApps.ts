import { spawn } from 'child_process';
import path from 'path';
import { fileURLToPath } from 'url';
import { setTimeout as delay } from 'timers/promises';
import { kubectlHasNamespace, KUBECTL_TIMEOUT, runKubectl } from './kubectl';
import { acquireWorkerLock, withSetupTime } from './workerLock';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(__dirname, '../../..');
const HACK_ISTIO = path.join(REPO_ROOT, 'hack/istio');
const SUPERVISOR = path.join(__dirname, 'demo-installer-supervisor.mjs');

export type DemoApp = 'bookinfo' | 'error-rates' | 'sleep' | 'loggers';

type DemoAppConfig = {
  deleteArg: string;
  namespace: string;
  optionalNamespace?: string;
  workloads: string[];
  installArgs: string[];
};

const DEMO_APP_CONFIG: Record<DemoApp, DemoAppConfig> = {
  bookinfo: {
    deleteArg: '--delete-bookinfo',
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
    deleteArg: '--delete',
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
  sleep: { deleteArg: '--delete-sleep', namespace: 'sleep', workloads: ['deployment/sleep'], installArgs: [] },
  loggers: {
    deleteArg: '--delete',
    namespace: 'loggers',
    workloads: ['deployment/custom-logger', 'deployment/json-logger'],
    installArgs: []
  }
};

const READY_TIMEOUT = 120_000;
const SCRIPT_TIMEOUT = 300_000;
const NAMESPACE_WAIT_TIMEOUT = 400_000;
const ARCH_TIMEOUT = 60_000;
const RESTORE_ATTEMPT_TIMEOUT = 10_000;

const SNAPSHOT_TIMEOUT = 2 * KUBECTL_TIMEOUT;
const READINESS_BUDGET = READY_TIMEOUT + SNAPSHOT_TIMEOUT + KUBECTL_TIMEOUT;
const INSTALL_BUDGET = 2 * SCRIPT_TIMEOUT + 2 * NAMESPACE_WAIT_TIMEOUT + ARCH_TIMEOUT + 5 * KUBECTL_TIMEOUT;
const INSTALL_LOCK_TIMEOUT = INSTALL_BUDGET + 5_000;
const DEMO_LOCK_TIMEOUT = 5 * 60_000;

// Run every installer script through the demo-installer supervisor. The
// supervisor — not this worker — owns the installer lock for the script's
// lifetime, so a killed worker cannot release the lock while the script
// still runs. The group kill below still reaches the whole script tree,
// because the supervisor and the script share a process group.
async function runInstaller(script: string, args: string[], timeout: number): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    const child = spawn(
      process.execPath,
      [SUPERVISOR, String(timeout), '--', path.join(HACK_ISTIO, script), ...args],
      {
        cwd: REPO_ROOT,
        detached: true,
        stdio: 'inherit'
      }
    );
    let expired = false;
    const stop = (): void => {
      if (child.pid) {
        try {
          process.kill(-child.pid, 'SIGKILL');
        } catch (error) {
          if ((error as NodeJS.ErrnoException).code !== 'ESRCH') {
            console.warn(`Could not stop ${script}: ${error}`);
          }
        }
      }
    };
    process.once('exit', stop);
    const timer = setTimeout(() => {
      expired = true;
      stop();
    }, timeout);
    const cleanup = (): void => {
      clearTimeout(timer);
      process.off('exit', stop);
    };
    child.once('error', error => {
      cleanup();
      reject(error);
    });
    child.once('close', (code, signal) => {
      cleanup();
      if (code === 0 && !expired) {
        resolve();
      } else {
        reject(new Error(`${script} ${expired ? `timed out after ${timeout}ms` : `exited with ${signal ?? code}`}`));
      }
    });
  });
}

async function getNodeArchitecture(): Promise<string> {
  const deadline = performance.now() + ARCH_TIMEOUT;
  let lastError: unknown;
  do {
    try {
      const arch = await runKubectl(
        [
          'get',
          'nodes',
          '-l',
          '!node-role.kubernetes.io/control-plane',
          '-o',
          'jsonpath={.items[0].metadata.labels.kubernetes\\.io/arch}'
        ],
        Math.min(5_000, Math.max(1, Math.ceil(deadline - performance.now())))
      );
      if (arch) {
        return arch;
      }
    } catch (error) {
      lastError = error;
    }
    await delay(Math.max(0, Math.min(1_000, deadline - performance.now())));
  } while (performance.now() < deadline);
  const arch = process.arch === 'x64' ? 'amd64' : process.arch;
  console.warn(`Could not detect node architecture${lastError ? `: ${lastError}` : ''}. Using ${arch}.`);
  return arch;
}

// --ignore-not-found does not suppress Forbidden: a restricted test account
// can install the demo yet be unable to read cluster-scoped CRDs or Kiali CRs
// across namespaces. Treat a failed discovery as "no Kiali CR" so the
// workload-readiness check stays in charge instead of failing the repair.
async function hasKialiCr(): Promise<boolean> {
  try {
    const crd = await runKubectl(['get', 'crd', 'kialis.kiali.io', '--ignore-not-found', '-o', 'name']);
    return Boolean(crd && (await runKubectl(['get', 'kiali', '--all-namespaces', '-o', 'name'])));
  } catch {
    return false;
  }
}

async function installDemoApp(demoapp: DemoApp): Promise<void> {
  const config = DEMO_APP_CONFIG[demoapp];
  const [primaryExists, namespaces, apiVersions, arch] = await Promise.all([
    kubectlHasNamespace(config.namespace),
    demoNamespaces(config),
    runKubectl(['api-versions']),
    getNodeArchitecture()
  ]);
  const clientArgs = apiVersions.includes('route.openshift.io/') ? [] : ['-c', 'kubectl'];
  // Preserve a deployment that deliberately uses only the alpha namespace.
  const betaArgs =
    config.optionalNamespace && primaryExists && namespaces.length === 1 ? ['--install-beta', 'false'] : [];
  const script = `install-${demoapp}-demo.sh`;
  if (primaryExists || namespaces.length > 1) {
    await runInstaller(script, [...clientArgs, ...betaArgs, config.deleteArg, 'true'], SCRIPT_TIMEOUT);
  }
  await runInstaller(script, [...clientArgs, ...betaArgs, ...config.installArgs, '-a', arch], SCRIPT_TIMEOUT);
  if (await hasKialiCr()) {
    for (const namespace of await demoNamespaces(config)) {
      await runInstaller('wait-for-namespace.sh', ['-n', namespace], NAMESPACE_WAIT_TIMEOUT);
    }
  }
}

type Workload = {
  kind: string;
  metadata: { generation: number; name: string };
  spec: { replicas: number };
  status?: { observedGeneration?: number; readyReplicas?: number; replicas?: number; updatedReplicas?: number };
};

async function demoNamespaces(config: DemoAppConfig): Promise<string[]> {
  const { namespace, optionalNamespace } = config;
  return optionalNamespace && (await kubectlHasNamespace(optionalNamespace))
    ? [namespace, optionalNamespace]
    : [namespace];
}

type DemoStatus = {
  unavailable: string[];
  pending: string[];
};

async function demoStatus(config: DemoAppConfig, namespaces: string[]): Promise<DemoStatus> {
  const kinds = [...new Set(config.workloads.map(resource => resource.split('/')[0]))].join(',');
  const status: DemoStatus = { unavailable: [], pending: [] };
  await Promise.all(
    namespaces.map(async namespace => {
      const { items }: { items: Workload[] } = JSON.parse(
        await runKubectl(['get', kinds, '-n', namespace, '-o', 'json'])
      );
      const workloads = new Map(items.map(item => [`${item.kind.toLowerCase()}/${item.metadata.name}`, item]));
      for (const resource of config.workloads) {
        const workload = workloads.get(resource);
        const label = `${namespace}/${resource}`;
        if (!workload) {
          status.unavailable.push(`${label} is missing`);
        } else if (workload.spec.replicas === 0) {
          status.unavailable.push(`${label} is scaled to zero`);
        } else {
          const { spec, status: observed } = workload;
          if (
            observed?.observedGeneration !== workload.metadata.generation ||
            observed?.readyReplicas !== spec.replicas ||
            observed?.replicas !== spec.replicas ||
            (workload.kind === 'Deployment' && observed?.updatedReplicas !== spec.replicas)
          ) {
            status.pending.push(
              `${label} has ${observed?.readyReplicas ?? 0}/${spec.replicas} replicas ready for the rollout`
            );
          }
        }
      }
    })
  );
  return status;
}

async function waitForDemo(demoapp: DemoApp): Promise<string[]> {
  const config = DEMO_APP_CONFIG[demoapp];
  const namespaces = await demoNamespaces(config);
  const deadline = performance.now() + READY_TIMEOUT;
  while (true) {
    const { unavailable, pending } = await demoStatus(config, namespaces);
    if (unavailable.length || !pending.length || performance.now() >= deadline) {
      return [...unavailable, ...pending];
    }
    await delay(Math.max(0, Math.min(1_000, deadline - performance.now())));
  }
}

function acquireDemoLock(demoapp: DemoApp): Promise<() => void> {
  return withSetupTime(DEMO_LOCK_TIMEOUT, () => acquireWorkerLock(`demo-${demoapp}`, DEMO_LOCK_TIMEOUT));
}

// Cleanup may restart an optional demo in a suite that does not require it to be installed.
export async function withDemoAppLock(demoapp: DemoApp, use: () => Promise<void>): Promise<void> {
  const release = await acquireDemoLock(demoapp);
  try {
    await use();
  } finally {
    release();
  }
}

/** A snapshot suffices for read-only callers. Repair and callbacks always own the demo lock. */
export async function ensureDemoApp(demoapp: DemoApp, use?: () => Promise<void>): Promise<void> {
  if (!use) {
    const config = DEMO_APP_CONFIG[demoapp];
    const status = await withSetupTime(SNAPSHOT_TIMEOUT, async () => demoStatus(config, await demoNamespaces(config)));
    if (!status.unavailable.length && !status.pending.length) {
      return;
    }
  }
  await withDemoAppLock(demoapp, async () => {
    // The demo can be deliberately scaled down while another worker owns the lock.
    // API errors propagate from waitForDemo. Only confirmed demo problems allow repair.
    const problems = await withSetupTime(READINESS_BUDGET, () => waitForDemo(demoapp));
    if (problems.length) {
      console.warn(`Repairing the ${demoapp} demo: ${problems.join(', ')}`);
      await withSetupTime(INSTALL_LOCK_TIMEOUT + INSTALL_BUDGET + READINESS_BUDGET, async () => {
        const releaseInstaller = await acquireWorkerLock('demo-installer', INSTALL_LOCK_TIMEOUT);
        try {
          await installDemoApp(demoapp);
        } finally {
          releaseInstaller();
        }
        const remaining = await waitForDemo(demoapp);
        if (remaining.length) {
          throw new Error(`The ${demoapp} demo is unready after repair: ${remaining.join(', ')}`);
        }
      });
    }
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
    const replicas = Number(
      await withSetupTime(KUBECTL_TIMEOUT, () =>
        runKubectl(['get', resource, '-n', namespace, '-o', 'jsonpath={.spec.replicas}'])
      )
    );
    if (!Number.isSafeInteger(replicas) || replicas < 1) {
      throw new Error(`Expected a positive replica count for ${namespace}/${resource}`);
    }
    const scale = (count: number) =>
      runKubectl(['scale', resource, '-n', namespace, `--replicas=${count}`], RESTORE_ATTEMPT_TIMEOUT);
    try {
      await withSetupTime(RESTORE_ATTEMPT_TIMEOUT, () => scale(0));
      await use({ deployment, namespace });
    } finally {
      // Once scale-up is accepted, the readiness check can wait for the rollout.
      // Keep fixture teardown short and preserve the original test error.
      await withSetupTime(2 * RESTORE_ATTEMPT_TIMEOUT + 1_000, async () => {
        try {
          await scale(replicas);
        } catch (error) {
          console.warn(`Restoring ${namespace}/${resource} failed, retrying: ${error}`);
          try {
            await scale(replicas);
          } catch (retryError) {
            console.warn(`Could not restore ${namespace}/${resource} to ${replicas} replicas: ${retryError}`);
          }
        }
      });
    }
  });
}
