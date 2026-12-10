import { test } from '../../fixtures/kialiFixtures';
import { ensureDemoApp } from '../../utils/demoApps';
import { isOfflineProject } from '../../utils/projects';
import { core2, coreCachingAndOffline, coreCachingOnly } from '../../utils/suite-tags';

test.describe('Workload details core-caching', () => {
  test.beforeEach(async ({ workloadDetailsPage }) => {
    // Offline runs serve bookinfo from the must-gather; there may be no cluster to install into.
    if (!isOfflineProject(test.info())) {
      await ensureDemoApp('bookinfo');
    }
    await workloadDetailsPage.open('bookinfo', 'details-v1');
  });

  test('See details for workload', coreCachingOnly, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.expectWorkloadDetails();
    await workloadDetailsPage.expectResourcesCard();
    await workloadDetailsPage.expectPodsCard();
    await workloadDetailsPage.expectIstioConfigCard();
    await workloadDetailsPage.expectLabelsCard();
    await workloadDetailsPage.expectAnnotationsCard();
  });

  test('See workload traffic information', coreCachingOnly, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.expectTrafficInformation();
  });

  test('See workload Inbound Metrics', coreCachingOnly, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.expectInboundMetrics();
  });

  test('See workload Outbound Metrics', coreCachingOnly, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.expectOutboundMetrics();
  });

  test('See Envoy clusters configuration for a workload', coreCachingAndOffline, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.filterEnvoyTab('Port', '9080', 'Clusters');
    await workloadDetailsPage.expectClustersTable();
  });

  test('See Envoy listeners configuration for a workload', coreCachingAndOffline, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.filterEnvoyTab('Destination', '9090', 'Listeners');
    await workloadDetailsPage.expectListenersTable();
  });

  test('See Envoy routes configuration for a workload', coreCachingAndOffline, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.filterEnvoyTab('Domains', 'details', 'Routes');
    await workloadDetailsPage.expectRoutesTable();
  });

  test('See Envoy bootstrap configuration for a workload', coreCachingAndOffline, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.openBootstrapTab();
    await workloadDetailsPage.expectBootstrapEditor();
  });

  test('See Envoy config configuration for a workload', coreCachingAndOffline, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.openConfigTab();
    await workloadDetailsPage.expectConfigEditor();
  });

  test('See Envoy metrics for a workload', coreCachingOnly, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.expectEnvoyMetrics();
  });
});

test.describe('Workload details Envoy memory overview', () => {
  test.beforeEach(async ({ workloadDetailsPage }) => {
    // Offline runs serve bookinfo from the must-gather; there may be no cluster to install into.
    if (!isOfflineProject(test.info())) {
      await ensureDemoApp('bookinfo');
    }
    await workloadDetailsPage.open('bookinfo', 'details-v1');
  });

  test('See Envoy memory overview for a workload', core2, async ({ workloadDetailsPage }) => {
    await workloadDetailsPage.expectEnvoyMemoryOverview();
    await workloadDetailsPage.expectEnvoyMemoryHealthy();
    await workloadDetailsPage.expectEnvoyMemorySummaryMetrics();
    await workloadDetailsPage.expectEnvoyMemoryChartStatistics();
  });
});
