// Shared helper functions for traffic graph mock data
import { getScenarioConfig, getItemHealthStatus } from '../../scenarios';
import type { MockAppHealth, MockRequestHealth } from '../utils';
import { createMockAppHealth, createMockRequestHealth, toBackendStatus } from '../utils';

export const createAppHealthData = (workloadName: string, namespace?: string, cluster?: string): MockAppHealth =>
  createMockAppHealth(workloadName, getItemHealthStatus(workloadName, namespace, cluster));

export const createServiceHealthData = (
  serviceName?: string,
  namespace?: string,
  cluster?: string
): MockRequestHealth =>
  createMockRequestHealth(serviceName ? getItemHealthStatus(serviceName, namespace, cluster) : 'healthy');

// Interface for node traffic
interface NodeTraffic {
  protocol: string;
  rates: Record<string, string>;
}

// Helper to create node traffic data with error rates
// itemName: the app/service/workload name for health lookup
// httpIn: inbound request rate (optional)
// httpOut: outbound request rate (optional)
// namespace: optional namespace for health status lookup
// cluster: optional cluster for cluster-specific health status lookup
export const createNodeTraffic = (
  itemName: string,
  httpIn?: string,
  httpOut?: string,
  namespace?: string,
  cluster?: string
): NodeTraffic[] => {
  const healthStatus = getItemHealthStatus(itemName, namespace, cluster);
  const errorRate = getScenarioConfig().errorRate;

  const rates: Record<string, string> = {};

  if (httpIn) {
    rates.httpIn = httpIn;
  }
  if (httpOut) {
    rates.httpOut = httpOut;
  }

  // Add error rates based on health status
  if (healthStatus === 'unhealthy') {
    const errorPct = errorRate + 10; // 500 + 503 errors
    rates.httpPercentErr = errorPct.toFixed(1);
  } else if (healthStatus === 'degraded') {
    const errorPct = Math.floor(errorRate / 2) + 5;
    rates.httpPercentErr = errorPct.toFixed(1);
  }

  return [{ protocol: 'http', rates }];
};

// Interface for edge traffic
interface EdgeTraffic {
  protocol: string;
  rates: Record<string, string>;
  responses: Record<string, { flags: Record<string, string>; hosts: Record<string, string> }>;
}

// Helper to create edge traffic data based on target's health
// targetName: the app/service/workload name of the edge target
// host: the hostname for the target (e.g., 'reviews:9080')
// rate: the request rate as a string (e.g., '10.00')
// namespace: optional namespace for health status lookup
// cluster: optional cluster for cluster-specific health status lookup
// Returns: { traffic, healthStatus } - traffic object and optional health status for the edge
export const createEdgeTraffic = (
  targetName: string,
  host: string,
  rate: string,
  namespace?: string,
  cluster?: string
): EdgeTraffic & { healthStatus?: string } => {
  const healthStatus = getItemHealthStatus(targetName, namespace, cluster);
  const errorRate = getScenarioConfig().errorRate;

  // Build responses based on health status
  const responses: Record<string, { flags: Record<string, string>; hosts: Record<string, string> }> = {};

  // Calculate rates object with error percentage
  const rateNum = parseFloat(rate);
  let rates: Record<string, string>;

  if (healthStatus === 'unhealthy') {
    const errorPct = errorRate + 10; // 500 errors + 503 errors
    const successPct = (100 - errorPct).toFixed(1);
    const error500Pct = errorRate.toFixed(1);
    const error503Pct = '10.0';
    const http5xxRate = ((rateNum * errorPct) / 100).toFixed(2);

    responses['200'] = { flags: { '-': successPct }, hosts: { [host]: successPct } };
    responses['500'] = { flags: { '-': error500Pct }, hosts: { [host]: error500Pct } };
    responses['503'] = { flags: { '-': error503Pct }, hosts: { [host]: error503Pct } };

    rates = {
      http: rate,
      http5xx: http5xxRate,
      httpPercentErr: errorPct.toFixed(1),
      httpPercentReq: '100.0'
    };
  } else if (healthStatus === 'degraded') {
    const errorPct = Math.floor(errorRate / 2) + 5; // 500 errors + 503 errors
    const successPct = (100 - errorPct).toFixed(1);
    const error500Pct = Math.floor(errorRate / 2).toFixed(1);
    const error503Pct = '5.0';
    const http5xxRate = ((rateNum * errorPct) / 100).toFixed(2);

    responses['200'] = { flags: { '-': successPct }, hosts: { [host]: successPct } };
    responses['500'] = { flags: { '-': error500Pct }, hosts: { [host]: error500Pct } };
    responses['503'] = { flags: { '-': error503Pct }, hosts: { [host]: error503Pct } };

    rates = {
      http: rate,
      http5xx: http5xxRate,
      httpPercentErr: errorPct.toFixed(1),
      httpPercentReq: '100.0'
    };
  } else {
    responses['200'] = { flags: { '-': '100.0' }, hosts: { [host]: '100.0' } };

    rates = {
      http: rate,
      httpPercentReq: '100.0'
    };
  }

  const backendStatus = toBackendStatus(healthStatus);
  return {
    protocol: 'http',
    rates,
    responses,
    healthStatus: backendStatus === 'Healthy' ? undefined : backendStatus
  };
};
