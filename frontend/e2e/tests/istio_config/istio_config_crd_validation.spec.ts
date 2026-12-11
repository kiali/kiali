import { test } from '../../fixtures/kialiFixtures';
import { crdResourceName } from '../../utils/crdValidationTest';
import { bookinfoRoutingTest } from '../../utils/bookinfoRoutingLock';
import { ensureDemoApp } from '../../utils/demoApps';
import { ensureGatewayApiCrds, isGatewayApiCrdInstalled } from '../../utils/gatewayApi';
import { isGatewayApiEnabled } from '../../utils/kialiConfig';
import {
  applyAuthorizationPolicy,
  applyDestinationRule,
  applyIstioGateway,
  applyK8sGateway,
  applyK8sReferenceGrant,
  applyPeerAuthentication,
  applySidecar,
  applyVirtualService,
  applyVirtualServiceWithSubset,
  cleanIstioSystemMeshResources,
  cleanIstioSystemTestResources,
  cleanSleepMtlsTestResources,
  restartAlphaBetaEnvoyConfig,
  deleteIstioConfig,
  deleteIstioGateway,
  patchAuthorizationPolicyFromSourceNamespace,
  patchAuthorizationPolicyFromSourcePrincipal,
  patchAuthorizationPolicyToOperationHost,
  patchAuthorizationPolicyToOperationMethod,
  patchDestinationRuleDisableMtls,
  patchDestinationRuleEnableMtls,
  patchDestinationRuleSubset,
  patchK8sGatewayAddress,
  patchPeerAuthenticationMtlsMode,
  patchSidecarWorkloadSelector,
  patchVirtualServiceAdditionalDestination,
  patchVirtualServiceGateways,
  patchVirtualServiceHosts,
  patchVirtualServiceRouteWeight,
  restoreBookinfoNetworking
} from '../../utils/istioCrdValidation';
import { deleteK8sGateway, deleteK8sReferenceGrant } from '../../utils/istioConfigResources';
import { selectNamespace, selectNamespaces, selectOnlyNamespaces, waitForNamespaceListed } from '../../utils/namespace';
import { crdValidationOnly } from '../../utils/suite-tags';

/**
 * Ensure the Gateway API CRDs exist. If they had to be installed during this run, Kiali's CRD
 * cache will not recognize them until restart, so skip rather than produce false results.
 */
function requireGatewayApiCrds(): void {
  if (isGatewayApiCrdInstalled()) {
    return;
  }
  ensureGatewayApiCrds();
  test.skip(!isGatewayApiCrdInstalled(), 'Gateway API CRDs not available on cluster');
  test.skip(true, 'Gateway API CRDs were installed during this run; restart Kiali and re-run');
}

const bookinfoTest = bookinfoRoutingTest();

test.describe('Istio Config CRD validation', () => {
  test.describe.configure({ timeout: 180_000 });

  test.afterAll(async () => {
    cleanSleepMtlsTestResources();
    await cleanIstioSystemTestResources();
  });

  test.describe('parallel', () => {
    test.describe.configure({ mode: 'parallel' });

    // Pages mounted in the first seconds of the run can fetch a namespace list
    // that still predates the sleep namespace (server cache lag); the dropdown
    // never refetches, so those pages would never show it.
    test.beforeAll(async ({ request }) => {
      await waitForNamespaceListed(request, 'sleep');
    });

    test('KIA0101 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      applyAuthorizationPolicy(name, 'bookinfo');
      patchAuthorizationPolicyFromSourceNamespace(name, 'bookinfo', 'bar');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'AuthorizationPolicy', name, 'warning');
      deleteIstioConfig('AuthorizationPolicy', name, 'bookinfo');
    });

    test('KIA0102 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const apName = crdResourceName(testInfo, 'foo');
      const drName = crdResourceName(testInfo, 'enable-mtls');
      await ensureDemoApp('bookinfo');
      applyDestinationRule(drName, 'bookinfo', '*.bookinfo.svc.cluster.local');
      applyAuthorizationPolicy(apName, 'bookinfo');
      patchAuthorizationPolicyToOperationMethod(apName, 'bookinfo', 'non-fully-qualified-grpc');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'AuthorizationPolicy', apName, 'warning');
      deleteIstioConfig('AuthorizationPolicy', apName, 'bookinfo');
      deleteIstioConfig('DestinationRule', drName, 'bookinfo');
    });

    test('KIA0106 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      applyAuthorizationPolicy(name, 'bookinfo');
      patchAuthorizationPolicyFromSourcePrincipal(name, 'bookinfo', 'cluster.local/ns/bookinfo/sa/sleep');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'AuthorizationPolicy', name, 'danger');
      deleteIstioConfig('AuthorizationPolicy', name, 'bookinfo');
    });

    test('KIA0201 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const foo = crdResourceName(testInfo, 'foo');
      const bar = crdResourceName(testInfo, 'bar');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyDestinationRule(foo, 'sleep', 'sleep');
      patchDestinationRuleSubset(foo, 'sleep', 'mysubset', 'version=v1');
      applyDestinationRule(bar, 'sleep', 'sleep');
      patchDestinationRuleSubset(bar, 'sleep', 'mysubset', 'version=v1');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'DestinationRule', foo, 'warning');
      await istioConfigPage.expectValidationStatus('sleep', 'DestinationRule', bar, 'warning');
      deleteIstioConfig('DestinationRule', foo, 'sleep');
      deleteIstioConfig('DestinationRule', bar, 'sleep');
    });

    test('KIA0202 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyDestinationRule(name, 'sleep', 'nonexistent');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'DestinationRule', name, 'warning');
      deleteIstioConfig('DestinationRule', name, 'sleep');
    });

    test('KIA0203 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const drName = crdResourceName(testInfo, 'foo');
      const vsName = crdResourceName(testInfo, 'foo-route');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyDestinationRule(drName, 'sleep', 'sleep');
      patchDestinationRuleSubset(drName, 'sleep', 'v1', 'version=v1');
      applyVirtualServiceWithSubset(vsName, 'sleep', 'foo-route', 'sleep', 'v1');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'DestinationRule', drName, 'danger');
      deleteIstioConfig('DestinationRule', drName, 'sleep');
      deleteIstioConfig('VirtualService', vsName, 'sleep');
    });

    test('KIA0209 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyDestinationRule(name, 'sleep', '*.sleep.svc.cluster.local');
      patchDestinationRuleSubset(name, 'sleep', 'v1', '');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'DestinationRule', name, 'warning');
      deleteIstioConfig('DestinationRule', name, 'sleep');
    });

    test('KIA0301 wildcard validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyIstioGateway(name, 'bookinfo', 'productpage.local', 80, 'app=productpage');
      applyIstioGateway(name, 'sleep', '*', 80, 'app=productpage');

      await istioConfigPage.open();
      await selectNamespaces(page, ['bookinfo', 'sleep']);
      await istioConfigPage.expectValidationStatus('bookinfo', 'Gateway', name, 'warning');
      await istioConfigPage.expectValidationStatus('sleep', 'Gateway', name, 'warning');
      deleteIstioGateway(name, 'sleep');
      deleteIstioGateway(name, 'bookinfo');
    });

    test('KIA0301 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyIstioGateway(name, 'bookinfo', 'productpage.local', 80, 'app=productpage');
      applyIstioGateway(name, 'sleep', 'productpage.local', 80, 'app=productpage');

      await istioConfigPage.open();
      await selectNamespaces(page, ['bookinfo', 'sleep']);
      await istioConfigPage.expectValidationStatus('bookinfo', 'Gateway', name, 'warning');
      await istioConfigPage.expectValidationStatus('sleep', 'Gateway', name, 'warning');
      deleteIstioGateway(name, 'sleep');
      deleteIstioGateway(name, 'bookinfo');
    });

    test('KIA0302 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyIstioGateway(name, 'sleep', 'foo.local', 80, 'app=foo');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'Gateway', name, 'warning');
      deleteIstioGateway(name, 'sleep');
    });

    test('KIA1004 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applySidecar(name, 'sleep', 'sleep/foo.sleep.svc.cluster.local');
      patchSidecarWorkloadSelector(name, 'sleep', 'app=sleep');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'Sidecar', name, 'warning');
      deleteIstioConfig('Sidecar', name, 'sleep');
    });

    test('KIA1101 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyVirtualService(name, 'sleep', 'foo-route', 'foo');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', name, 'warning');
      deleteIstioConfig('VirtualService', name, 'sleep');
    });

    test('KIA1102 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      deleteIstioGateway(name, 'sleep');
      deleteIstioConfig('DestinationRule', name, 'sleep');
      applyVirtualService(name, 'sleep', 'foo-route', 'sleep');
      patchVirtualServiceHosts(name, 'sleep', 'sleep');
      patchVirtualServiceGateways(name, 'sleep', 'foo');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', name, 'danger');
      deleteIstioConfig('VirtualService', name, 'sleep');
    });

    test('VirtualService references to Gateway', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const gwName = crdResourceName(testInfo, 'foo');
      const vsName = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyIstioGateway(gwName, 'bookinfo', 'productpage.local', 80, 'app=productpage');
      applyVirtualService(vsName, 'sleep', 'foo-route', 'sleep');
      patchVirtualServiceHosts(vsName, 'sleep', 'sleep');
      patchVirtualServiceGateways(vsName, 'sleep', `bookinfo/${gwName}`);

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', vsName, 'success');
      deleteIstioConfig('VirtualService', vsName, 'sleep');
      deleteIstioGateway(gwName, 'bookinfo');
    });

    test('KIA1104 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyVirtualService(name, 'sleep', 'foo-route', 'sleep');
      patchVirtualServiceRouteWeight(name, 'sleep', 10);

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', name, 'warning');
      deleteIstioConfig('VirtualService', name, 'sleep');
    });

    test('KIA1105 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const vsName = crdResourceName(testInfo, 'foo');
      const drName = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyVirtualServiceWithSubset(vsName, 'sleep', 'foo-route', 'sleep', 'v1');
      patchVirtualServiceRouteWeight(vsName, 'sleep', 50);
      patchVirtualServiceAdditionalDestination(vsName, 'sleep', 'sleep', 'v1', 50);
      applyDestinationRule(drName, 'sleep', 'sleep');
      patchDestinationRuleSubset(drName, 'sleep', 'v1', 'version=v1');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', vsName, 'warning');
      deleteIstioConfig('DestinationRule', drName, 'sleep');
      deleteIstioConfig('VirtualService', vsName, 'sleep');
    });

    test(
      'Duplicate validation codes are grouped on the detail page',
      crdValidationOnly,
      async ({ istioConfigPage, page }, testInfo) => {
        const vsName = crdResourceName(testInfo, 'bar');
        const drName = crdResourceName(testInfo, 'bar');
        await ensureDemoApp('bookinfo');
        await ensureDemoApp('sleep');
        applyVirtualServiceWithSubset(vsName, 'sleep', 'bar-route', 'sleep', 'v1');
        patchVirtualServiceRouteWeight(vsName, 'sleep', 50);
        patchVirtualServiceAdditionalDestination(vsName, 'sleep', 'sleep', 'v1', 50);
        applyDestinationRule(drName, 'sleep', 'sleep');
        patchDestinationRuleSubset(drName, 'sleep', 'v1', 'version=v1');

        await istioConfigPage.open();
        await istioConfigPage.refreshList();
        await selectNamespace(page, 'sleep');
        await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', vsName, 'warning');
        await istioConfigPage.openConfigByRow('sleep', 'VirtualService', vsName);
        await istioConfigPage.expectGroupedValidationMessage('KIA1105', 2);
        deleteIstioConfig('DestinationRule', drName, 'sleep');
        deleteIstioConfig('VirtualService', vsName, 'sleep');
      }
    );

    test('KIA1106 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const foo = crdResourceName(testInfo, 'foo');
      const bar = crdResourceName(testInfo, 'bar');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyVirtualService(foo, 'sleep', 'foo-route', 'sleep');
      patchVirtualServiceHosts(foo, 'sleep', 'sleep');
      applyVirtualService(bar, 'sleep', 'bar-route', 'sleep');
      patchVirtualServiceHosts(bar, 'sleep', 'sleep');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', foo, 'warning');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', bar, 'warning');
      deleteIstioConfig('VirtualService', foo, 'sleep');
      deleteIstioConfig('VirtualService', bar, 'sleep');
    });

    test('KIA1107 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      // Unique host avoids false "success" when parallel tests create a DR with subset v1 for "sleep".
      const routeHost = crdResourceName(testInfo, 'missing-host');
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      applyVirtualServiceWithSubset(name, 'sleep', 'foo-route', routeHost, 'v1');
      deleteIstioConfig('DestinationRule', name, 'sleep');
      deleteIstioGateway(name, 'sleep');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationStatus('sleep', 'VirtualService', name, 'warning');
      deleteIstioConfig('VirtualService', name, 'sleep');
    });

    test('KIA1502 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const gatewayApiEnabled = await isGatewayApiEnabled(page.request);
      test.skip(!gatewayApiEnabled, 'gateway API not enabled on cluster');

      requireGatewayApiCrds();

      const foo = crdResourceName(testInfo, 'foo');
      const bar = crdResourceName(testInfo, 'bar');
      await ensureDemoApp('bookinfo');
      deleteK8sGateway(foo, 'bookinfo');
      deleteK8sGateway(bar, 'bookinfo');
      applyK8sGateway(foo, 'bookinfo', 'google.com', 'HTTP', '80', 'istio');
      applyK8sGateway(bar, 'bookinfo', 'secondary.com', 'HTTP', '9080', 'istio');
      patchK8sGatewayAddress(foo, 'bookinfo', 'Hostname', 'example.com');
      patchK8sGatewayAddress(bar, 'bookinfo', 'Hostname', 'example.com');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'K8sGateway', foo, 'warning');
      await istioConfigPage.expectValidationStatus('bookinfo', 'K8sGateway', bar, 'warning');
      deleteK8sGateway(foo, 'bookinfo');
      deleteK8sGateway(bar, 'bookinfo');
    });

    test('KIA1504 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const gatewayApiEnabled = await isGatewayApiEnabled(page.request);
      test.skip(!gatewayApiEnabled, 'gateway API not enabled on cluster');

      requireGatewayApiCrds();

      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      deleteK8sGateway(name, 'bookinfo');
      applyK8sGateway(name, 'bookinfo', 'google.com', 'HTTP', '80', 'nonexistentname');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'K8sGateway', name, 'danger');
      deleteK8sGateway(name, 'bookinfo');
    });

    test('KIA1601 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const gatewayApiEnabled = await isGatewayApiEnabled(page.request);
      test.skip(!gatewayApiEnabled, 'gateway API not enabled on cluster');

      requireGatewayApiCrds();

      const name = crdResourceName(testInfo, 'foo');
      await ensureDemoApp('bookinfo');
      deleteK8sReferenceGrant(name, 'bookinfo');
      applyK8sReferenceGrant(name, 'bookinfo', 'nonexistent');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'K8sReferenceGrant', name, 'danger');
      deleteK8sReferenceGrant(name, 'bookinfo');
    });
  });

  // sleep + istio-system mTLS tests contend on PeerAuthentication/default — one worker, in order.
  test.describe('mTLS contention', () => {
    test.describe.configure({ mode: 'serial' });

    test.beforeAll(async ({ request }) => {
      await ensureDemoApp('bookinfo');
      await ensureDemoApp('sleep');
      // ensureDemoApp proves the namespace exists in the cluster, not that
      // Kiali's cached namespace list includes it yet.
      await waitForNamespaceListed(request, 'sleep');
    });

    test.beforeEach(() => {
      cleanSleepMtlsTestResources();
      cleanIstioSystemMeshResources();
    });

    // Alpha/beta rollout only after KIA0208/KIA0506/KIA1006 (namespace cleanup gate).
    test.afterEach(async ({ page }, testInfo) => {
      void page;
      cleanSleepMtlsTestResources();
      cleanIstioSystemMeshResources();
      if (/KIA0208|KIA0506|KIA1006/.test(testInfo.title)) {
        await restartAlphaBetaEnvoyConfig();
      }
    });

    test('KIA0207 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const drName = crdResourceName(testInfo, 'disable-mtls');
      applyDestinationRule(drName, 'sleep', '*.sleep.svc.cluster.local');
      patchDestinationRuleDisableMtls(drName, 'sleep');
      applyPeerAuthentication('default', 'sleep');
      patchPeerAuthenticationMtlsMode('default', 'sleep', 'STRICT');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.primeValidationFromDetails('sleep', 'PeerAuthentication', 'default');
      await istioConfigPage.expectValidationOnDetailsPage('sleep', 'DestinationRule', drName, 'KIA0207');
    });

    // Must run before KIA0505: sleep PeerAuthentication DISABLE blocks KIA0208 mesh validation.
    test('KIA0208 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const drName = crdResourceName(testInfo, 'disable-mtls');
      applyDestinationRule(drName, 'sleep', '*.sleep.svc.cluster.local');
      patchDestinationRuleDisableMtls(drName, 'sleep');
      applyPeerAuthentication('default', 'istio-system');
      patchPeerAuthenticationMtlsMode('default', 'istio-system', 'STRICT');

      await istioConfigPage.waitForIstioObjectDetails('istio-system', 'PeerAuthentication', 'default');
      await istioConfigPage.waitForIstioObjectDetails('sleep', 'DestinationRule', drName);

      await istioConfigPage.open();
      await selectOnlyNamespaces(page, ['istio-system']);
      await istioConfigPage.primeValidationFromDetails('istio-system', 'PeerAuthentication', 'default');
      await istioConfigPage.expectValidationStatus('sleep', 'DestinationRule', drName, 'danger');
      deleteIstioConfig('DestinationRule', drName, 'sleep');
    });

    test('KIA0505 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const drName = crdResourceName(testInfo, 'enable-mtls');
      applyDestinationRule(drName, 'sleep', '*.sleep.svc.cluster.local');
      patchDestinationRuleEnableMtls(drName, 'sleep');
      applyPeerAuthentication('default', 'sleep');
      patchPeerAuthenticationMtlsMode('default', 'sleep', 'DISABLE');

      await istioConfigPage.open();
      await selectNamespace(page, 'sleep');
      await istioConfigPage.expectValidationOnDetailsPage('sleep', 'PeerAuthentication', 'default', 'KIA0505');
    });

    test('KIA0506 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const drName = crdResourceName(testInfo, 'enable-mtls');
      applyDestinationRule(drName, 'sleep', '*.local');
      patchDestinationRuleEnableMtls(drName, 'sleep');
      applyPeerAuthentication('default', 'istio-system');
      patchPeerAuthenticationMtlsMode('default', 'istio-system', 'DISABLE');

      await istioConfigPage.open();
      await selectNamespace(page, 'istio-system');
      await istioConfigPage.expectValidationOnDetailsPage('istio-system', 'PeerAuthentication', 'default', 'KIA0506');
      deleteIstioConfig('DestinationRule', drName, 'sleep');
    });

    test('KIA1006 validation', crdValidationOnly, async ({ istioConfigPage, page }) => {
      applySidecar('default', 'istio-system', 'default/sleep.sleep.svc.cluster.local');
      patchSidecarWorkloadSelector('default', 'istio-system', 'app=grafana');

      await istioConfigPage.open();
      await selectNamespace(page, 'istio-system');
      await istioConfigPage.expectValidationStatus('istio-system', 'Sidecar', 'default', 'warning');
      deleteIstioConfig('Sidecar', 'default', 'istio-system');
    });
  });

  // Deletes the bookinfo demo VirtualService — must not run concurrently with other bookinfo tests.
  bookinfoTest.describe('bookinfo networking', () => {
    bookinfoTest.describe.configure({ mode: 'serial' });

    // The test deletes the demo VirtualService up front. Restore it in afterEach so a failed
    // assertion cannot leak the deletion: Jenkins runs every suite sequentially against one
    // cluster, and all later suites would run without bookinfo traffic.
    bookinfoTest.afterEach(async ({ page }, testInfo) => {
      // Playwright requires the first hook argument to be a destructuring pattern.
      void page;
      deleteIstioConfig('AuthorizationPolicy', crdResourceName(testInfo, 'foo'), 'bookinfo');
      await restoreBookinfoNetworking();
    });

    bookinfoTest('KIA0104 validation', crdValidationOnly, async ({ istioConfigPage, page }, testInfo) => {
      const name = crdResourceName(testInfo, 'foo');
      deleteIstioConfig('VirtualService', 'bookinfo', 'bookinfo');
      applyAuthorizationPolicy(name, 'bookinfo');
      // Single-dot hosts whose suffix is not a known namespace are treated as HTTP Host
      // header matchers and skipped by the checker; "bookinfo" keeps it registry-validated.
      patchAuthorizationPolicyToOperationHost(name, 'bookinfo', 'missing.bookinfo');

      await istioConfigPage.open();
      await istioConfigPage.refreshList();
      await selectNamespace(page, 'bookinfo');
      await istioConfigPage.expectValidationStatus('bookinfo', 'AuthorizationPolicy', name, 'warning');
    });
  });
});
