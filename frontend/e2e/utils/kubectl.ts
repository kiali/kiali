import { execFile, execSync } from 'child_process';
import { promisify } from 'util';

export const KUBECTL_TIMEOUT = 35_000;
const exec = promisify(execFile);

export async function runKubectl(args: string[], timeout = KUBECTL_TIMEOUT): Promise<string> {
  const requestTimeout = Math.max(1, timeout - Math.min(5_000, Math.floor(timeout / 2)));
  const { stdout } = await exec('kubectl', [`--request-timeout=${requestTimeout}ms`, ...args], {
    encoding: 'utf8',
    timeout,
    killSignal: 'SIGKILL',
    maxBuffer: 16 * 1024 * 1024
  });
  return stdout.trim();
}

export async function kubectlHasNamespace(namespace: string): Promise<boolean> {
  return Boolean(await runKubectl(['get', 'namespace', namespace, '--ignore-not-found', '-o', 'name']));
}

type KubectlExecResult = {
  exitCode: number;
  stderr: string;
  stdout: string;
};

export function kubectlExec(command: string, failOnNonZeroExit = false): KubectlExecResult {
  try {
    // Allow the existing 240s rollout commands to finish while bounding stuck CLIs.
    const stdout = execSync(command, { encoding: 'utf8', timeout: 250_000, killSignal: 'SIGKILL' });
    return { exitCode: 0, stderr: '', stdout: stdout.trim() };
  } catch (error) {
    const execError = error as { status?: number; stderr?: Buffer | string; stdout?: Buffer | string };
    const result: KubectlExecResult = {
      exitCode: execError.status ?? 1,
      stderr: (execError.stderr ?? '').toString().trim(),
      stdout: (execError.stdout ?? '').toString().trim()
    };
    if (failOnNonZeroExit) {
      throw error;
    }
    return result;
  }
}

export function kubectlNamespaceExists(namespace: string): boolean {
  const { exitCode } = kubectlExec(`kubectl get namespace ${namespace}`);
  return exitCode === 0;
}

export function kubectlScale(namespace: string, deployment: string, replicas: number): void {
  kubectlExec(`kubectl scale -n ${namespace} --replicas=${replicas} deployment/${deployment}`, true);
}

/** Scales a deployment and waits for the rollout (no restart). */
export function kubectlScaleDeployment(namespace: string, deployment: string, replicas: number): void {
  kubectlScale(namespace, deployment, replicas);
  kubectlExec(`kubectl rollout status deployment ${deployment} -n ${namespace} --timeout=120s`, true);
}

export function kubectlRolloutRestart(namespace: string, deployment: string): void {
  kubectlExec(`kubectl rollout restart deployment ${deployment} -n ${namespace}`, true);
  kubectlExec(`kubectl rollout status deployment ${deployment} -n ${namespace} --timeout=120s`, true);
}

export function kubectlDelete(resourceArgs: string): KubectlExecResult {
  return kubectlExec(`kubectl delete ${resourceArgs}`, false);
}
