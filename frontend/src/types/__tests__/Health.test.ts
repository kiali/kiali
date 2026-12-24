import * as H from '../Health';
import { DEGRADED, HEALTHY } from '../Health';
import type { ToleranceConfig } from '../ServerConfig';
import { setServerConfig } from '../../config/ServerConfig';
import { healthConfig } from '../__testData__/HealthConfig';

const toleranceDefault: ToleranceConfig = {
  code: '',
  failure: 20,
  degraded: 0.1
};

describe('Health', () => {
  beforeAll(() => {
    setServerConfig(healthConfig);
  });
  it('should check ratio with 0 valid', () => {
    expect(H.ratioCheck(0, 3, 3, 3)).toEqual(H.FAILURE);
  });
  it('should check ratio with some valid', () => {
    expect(H.ratioCheck(1, 3, 3, 3)).toEqual(H.DEGRADED);
  });
  it('should check ratio with all valid', () => {
    expect(H.ratioCheck(3, 3, 3, 3)).toEqual(H.HEALTHY);
  });
  it('should check ratio with no item', () => {
    expect(H.ratioCheck(0, 0, 0, 0)).toEqual(H.HEALTHY);
  });
  it('labels scaled-to-zero apps and workloads as healthy', () => {
    const workloadStatus: H.WorkloadStatus = {
      availableReplicas: 0,
      currentReplicas: 0,
      desiredReplicas: 0,
      name: 'idle-worker',
      syncedProxies: -1
    };
    const ctx = { rateInterval: 60 };
    const status = { status: 'Healthy' };
    const app = H.AppHealth.fromJson('test', 'worker', { workloadStatuses: [workloadStatus], status }, ctx);
    const workload = H.WorkloadHealth.fromJson('test', 'idle-worker', { workloadStatus, status }, ctx);
    const unhealthy = H.WorkloadHealth.fromJson(
      'test',
      'idle-worker',
      { workloadStatus, status: { status: 'Failure' } },
      ctx
    );

    expect(app.getStatus()).toBe(H.HEALTHY);
    expect(H.getHealthStatusLabel(app)).toBe('Scaled to 0');
    expect(workload.getStatus()).toBe(H.HEALTHY);
    expect(H.getHealthStatusLabel(workload)).toBe('Scaled to 0');
    expect(H.getHealthStatusLabel(unhealthy)).toBe('Failure');
    const replicaItem = unhealthy.getWorkloadStatus()?.children?.[0];
    expect(replicaItem && H.formatHealthSubItemText(replicaItem)).toBe('idle-worker: Scaled to 0');
  });

  it('should check ratio pending Pods', () => {
    // 3 Pods with problems
    expect(H.ratioCheck(3, 6, 3, 3)).toEqual(H.FAILURE);
  });
  it('should check ratio unsynced proxies', () => {
    // 3 Pods with problems
    expect(H.ratioCheck(3, 3, 3, 2)).toEqual(H.DEGRADED);
  });
  it('should merge status with correct priority', () => {
    let status = H.mergeStatus(H.NA, H.HEALTHY);
    expect(status).toEqual(H.HEALTHY);
    status = H.mergeStatus(status, H.DEGRADED);
    expect(status).toEqual(H.DEGRADED);
    status = H.mergeStatus(status, H.FAILURE);
    expect(status).toEqual(H.FAILURE);
    status = H.mergeStatus(status, H.DEGRADED); // commutativity
    expect(status).toEqual(H.FAILURE);
    status = H.mergeStatus(status, H.HEALTHY);
    expect(status).toEqual(H.FAILURE);
    status = H.mergeStatus(status, H.NA);
    expect(status).toEqual(H.FAILURE);
  });
  it('should not get requests error ratio', () => {
    const result = H.getRequestErrorsStatus(-1);
    expect(result.status).toEqual(H.NA);
    expect(result.violation).toBeUndefined();
  });
  it('should get healthy requests error ratio', () => {
    const result = H.getRequestErrorsStatus(0, toleranceDefault);
    expect(result.status).toEqual(H.HEALTHY);
    expect(result.value).toEqual(0);
    expect(result.violation).toBeUndefined();
  });
  it('should get degraded requests error ratio', () => {
    const result = H.getRequestErrorsStatus(0.1, toleranceDefault);
    expect(result.status).toEqual(H.DEGRADED);
    expect(result.value).toEqual(10);
    expect(result.violation).toEqual('10.00%>=0.1%');
  });
  it('should get failing requests error ratio', () => {
    const result = H.getRequestErrorsStatus(0.5, toleranceDefault);
    expect(result.status).toEqual(H.FAILURE);
    expect(result.value).toEqual(50);
    expect(result.violation).toEqual('50.00%>=20%');
  });
  it('should treat failure: 0 as Failure when there are errors (matches server applyThresholds)', () => {
    const tol: ToleranceConfig = { code: '', degraded: 10, failure: 0 };
    expect(H.getRequestErrorsStatus(0.15, tol).status).toEqual(H.FAILURE);
    expect(H.getRequestErrorsStatus(0.05, tol).status).toEqual(H.FAILURE);
  });
  it('should use Failure when failure is 0 and degraded is 0 but there are errors', () => {
    const tol: ToleranceConfig = { code: '', degraded: 0, failure: 0 };
    expect(H.getRequestErrorsStatus(0.01, tol).status).toEqual(H.FAILURE);
  });
  it('should get comparable error ratio with NA', () => {
    const r1 = H.getRequestErrorsStatus(-1, toleranceDefault);
    const r2 = H.getRequestErrorsStatus(0, toleranceDefault);
    expect(r2.value).toBeGreaterThan(r1.value);
    expect(r1.value).toBeLessThan(r2.value);
  });
  it('should not ignore error rates when has sidecar', () => {
    const health = new H.AppHealth(
      'bookinfo',
      'reviews',
      [{ availableReplicas: 1, currentReplicas: 1, desiredReplicas: 1, name: 'a', syncedProxies: 1 }],
      { inbound: {}, outbound: {}, healthAnnotations: {} },
      { rateInterval: 60, hasSidecar: true, hasAmbient: false }
    );
    expect(health.health.items).toHaveLength(2);
  });
  it('should ignore error rates when no sidecar', () => {
    const health = new H.AppHealth(
      'bookinfo',
      'reviews',
      [{ availableReplicas: 1, currentReplicas: 1, desiredReplicas: 1, name: 'a', syncedProxies: 1 }],
      { inbound: {}, outbound: {}, healthAnnotations: {} },
      { rateInterval: 60, hasSidecar: false, hasAmbient: false }
    );
    expect(health.health.items).toHaveLength(1);
  });

  describe('the proxy status section', () => {
    it('should successful proxy status section', () => {
      const health = new H.AppHealth(
        'bookinfo',
        'reviews',
        [
          {
            availableReplicas: 1,
            currentReplicas: 1,
            desiredReplicas: 1,
            name: 'a',
            syncedProxies: 1
          }
        ],
        { inbound: {}, outbound: {}, healthAnnotations: {} },
        { rateInterval: 60, hasSidecar: true, hasAmbient: false }
      );
      expect(health.health.items).toHaveLength(2);

      const proxyStatus = health.health.items[0];
      expect(H.getHealthItemDisplayTitle(proxyStatus)).toEqual('Pod Status');
      expect(proxyStatus.status).toEqual(HEALTHY);

      expect(proxyStatus.children).toHaveLength(1);
      if (proxyStatus.children) {
        expect(proxyStatus.children[0].status).toEqual(HEALTHY);
        expect(proxyStatus.children[0].text).toEqual('a: 1 / 1');
      }
    });

    it('should aggregate the proxy status components', () => {
      const health = new H.AppHealth(
        'bookinfo',
        'reviews',
        [
          {
            availableReplicas: 1,
            currentReplicas: 1,
            desiredReplicas: 1,
            name: 'a',
            syncedProxies: 0
          },
          {
            availableReplicas: 1,
            currentReplicas: 1,
            desiredReplicas: 1,
            name: 'b',
            syncedProxies: 0
          }
        ],
        { inbound: {}, outbound: {}, healthAnnotations: {} },
        { rateInterval: 60, hasSidecar: true, hasAmbient: false }
      );
      expect(health.health.items).toHaveLength(2);

      const proxyStatus = health.health.items[0];
      expect(H.getHealthItemDisplayTitle(proxyStatus)).toEqual('Pod Status');
      expect(proxyStatus.status).toEqual(DEGRADED);

      expect(proxyStatus.children).toHaveLength(2);
      if (proxyStatus.children) {
        expect(proxyStatus.children[0].status).toEqual(DEGRADED);
        expect(proxyStatus.children[0].text).toEqual('a: 1 / 1 (1 proxy unsynced)');
        expect(proxyStatus.children[1].status).toEqual(DEGRADED);
        expect(proxyStatus.children[1].text).toEqual('b: 1 / 1 (1 proxy unsynced)');
      }
    });
  });
});
