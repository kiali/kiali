import { test } from '../../fixtures/kialiFixtures';
import { ensureDemoApp } from '../../utils/demoApps';
import { waypointTracingOnly } from '../../utils/suite-tags';
import {
  expectSpanDetails,
  expectTraceDetails,
  expectTraceScatterplot,
  filterSpansByApp,
  filterSpansByWorkload,
  openTracesTab,
  selectTrace,
  selectTraceWithMinSpans,
  waitForTracesViaApi
} from '../../utils/tracingHelpers';

test.describe('Waypoint tracing details', () => {
  // 240s so the 180s waitForTracesViaApi poll fires before the test timeout and
  // its informative error (list size / status) reaches the JUnit report instead of a
  // generic test timeout.
  test.describe.configure({ timeout: 240_000 });

  test(
    'See workload tracing info after selecting a trace',
    waypointTracingOnly,
    async ({ page, request, workloadDetailsPage }) => {
      await ensureDemoApp('bookinfo');
      const traces = await waitForTracesViaApi(request, 'workload', 'bookinfo', 'details-v1');
      await workloadDetailsPage.open('bookinfo', 'details-v1');
      await openTracesTab(page);
      await expectTraceScatterplot(page);
      await selectTrace(page, traces[0]?.traceID);
      await expectTraceDetails(page);
    }
  );

  test(
    'See workload span info after selecting a span',
    waypointTracingOnly,
    async ({ page, request, workloadDetailsPage }) => {
      await ensureDemoApp('bookinfo');
      const traces = await waitForTracesViaApi(request, 'workload', 'bookinfo', 'details-v1', 4);
      await workloadDetailsPage.open('bookinfo', 'details-v1');
      await openTracesTab(page);
      await expectTraceScatterplot(page);
      await selectTraceWithMinSpans(page, 4, traces[0]?.traceID);
      await expectSpanDetails(page, { expectMetricsLoaded: false });
      await filterSpansByWorkload(page, 'details-v1');
    }
  );

  const ambientCanaryServiceNs = 'test-ambient-canary-service';

  test(
    'See stable service traces when service name differs from app label',
    waypointTracingOnly,
    async ({ page, request, serviceDetailsPage }) => {
      const traces = await waitForTracesViaApi(request, 'service', ambientCanaryServiceNs, 'myapp-stable');
      await serviceDetailsPage.open(ambientCanaryServiceNs, 'myapp-stable');
      await openTracesTab(page);
      await expectTraceScatterplot(page);
      await selectTrace(page, traces[0]?.traceID);
      await expectTraceDetails(page);
    }
  );

  test(
    'See canary service traces when service name differs from app label',
    waypointTracingOnly,
    async ({ page, request, serviceDetailsPage }) => {
      const traces = await waitForTracesViaApi(request, 'service', ambientCanaryServiceNs, 'myapp-canary');
      await serviceDetailsPage.open(ambientCanaryServiceNs, 'myapp-canary');
      await openTracesTab(page);
      await expectTraceScatterplot(page);
      await selectTrace(page, traces[0]?.traceID);
      await expectTraceDetails(page);
    }
  );

  test(
    'See graph traces for details service details',
    waypointTracingOnly,
    async ({ page, request, serviceDetailsPage }) => {
      await ensureDemoApp('bookinfo');
      const traces = await waitForTracesViaApi(request, 'service', 'bookinfo', 'details');
      await serviceDetailsPage.open('bookinfo', 'details');
      await openTracesTab(page);
      await expectTraceScatterplot(page);
      await selectTrace(page, traces[0]?.traceID);
      await expectTraceDetails(page);
    }
  );

  test(
    'See span info after selecting service span',
    waypointTracingOnly,
    async ({ page, request, serviceDetailsPage }) => {
      await ensureDemoApp('bookinfo');
      const traces = await waitForTracesViaApi(request, 'service', 'bookinfo', 'details', 4);
      await serviceDetailsPage.open('bookinfo', 'details');
      await openTracesTab(page);
      await expectTraceScatterplot(page);
      await selectTraceWithMinSpans(page, 4, traces[0]?.traceID);
      await expectSpanDetails(page, { expectMetricsLoaded: false });
    }
  );

  test('See tracing info after selecting a trace', waypointTracingOnly, async ({ appDetailsPage, page, request }) => {
    await ensureDemoApp('bookinfo');
    const traces = await waitForTracesViaApi(request, 'app', 'bookinfo', 'details');
    await appDetailsPage.openApp('bookinfo', 'details');
    await openTracesTab(page);
    await expectTraceScatterplot(page);
    await selectTrace(page, traces[0]?.traceID);
    await expectTraceDetails(page);
  });

  test('See span info after selecting app span', waypointTracingOnly, async ({ appDetailsPage, page, request }) => {
    await ensureDemoApp('bookinfo');
    const traces = await waitForTracesViaApi(request, 'app', 'bookinfo', 'details', 4);
    await appDetailsPage.openApp('bookinfo', 'details');
    await openTracesTab(page);
    await expectTraceScatterplot(page);
    await selectTraceWithMinSpans(page, 4, traces[0]?.traceID);
    await expectSpanDetails(page, { expectMetricsLoaded: false });
    await filterSpansByApp(page, 'details', 'waypoint');
  });
});
