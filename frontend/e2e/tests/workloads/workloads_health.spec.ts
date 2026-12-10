import { test } from '../../fixtures/kialiFixtures';
import { ensureDemoApp } from '../../utils/demoApps';
import { waitForWorkloadHealthStatus } from '../../utils/health';
import { core2 } from '../../utils/suite-tags';

test.describe('Workloads list idle health', () => {
  test.use({ demoToScaleDown: { app: 'sleep' } });

  test(
    'The idle status of a workload is reported in the list of workloads',
    core2,
    async ({ workloadsPage, request, scaledDownDeployment }) => {
      const { deployment, namespace } = scaledDownDeployment;
      await waitForWorkloadHealthStatus(request, namespace, deployment, 'Not Ready');
      await workloadsPage.openListWithNamespace(namespace);
      await workloadsPage.expectWorkloadListedAs(namespace, deployment, 'idle');
      await workloadsPage.expectWorkloadHealthStatus(namespace, deployment, 'Not Ready');
    }
  );
});

test.describe('Workloads list error-rates health statuses', () => {
  test(
    'The failing status of a workload is reported in the list of workloads',
    core2,
    async ({ workloadsPage, request }) => {
      await ensureDemoApp('error-rates');
      await waitForWorkloadHealthStatus(request, 'alpha', 'v-server', 'Failure');
      await workloadsPage.openListWithNamespace('alpha');
      await workloadsPage.expectWorkloadListedAs('alpha', 'v-server', 'failure');
      await workloadsPage.expectWorkloadHealthStatus('alpha', 'v-server', 'Failure');
    }
  );

  test(
    'The degraded status of a workload is reported in the list of workloads',
    core2,
    async ({ workloadsPage, request }) => {
      await ensureDemoApp('error-rates');
      await waitForWorkloadHealthStatus(request, 'alpha', 'b-client', 'Degraded');
      await workloadsPage.openListWithNamespace('alpha');
      await workloadsPage.expectWorkloadListedAs('alpha', 'b-client', 'degraded');
      await workloadsPage.expectWorkloadHealthStatus('alpha', 'b-client', 'Degraded');
    }
  );
});
