import { test as base } from '../fixtures/kialiFixtures';
import { ensureDemoApp, withDemoAppLock } from './demoApps';
import { isGatewayApiEnabled } from './kialiConfig';
import { withSetupTime } from './workerLock';

/** Keep the gateway check outside the shared lock, then protect routing and demo repair with the same lock. */
export function bookinfoRoutingTest({ requireGatewayApi = false, checkDemo = true } = {}) {
  return base.extend<{ bookinfoRouting: void }>({
    bookinfoRouting: [
      async ({ request }, use) => {
        if (requireGatewayApi) {
          const enabled = await withSetupTime(60_000, () => isGatewayApiEnabled(request));
          base.skip(!enabled, 'Gateway API is not enabled');
        }
        if (checkDemo) {
          await ensureDemoApp('bookinfo', use);
        } else {
          // Multicluster suites provision Bookinfo across clusters.
          await withDemoAppLock('bookinfo', use);
        }
      },
      { auto: true, timeout: 60_000 }
    ]
  });
}
