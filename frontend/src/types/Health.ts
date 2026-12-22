import {
  CheckCircleIcon,
  ExclamationCircleIcon,
  ExclamationTriangleIcon,
  InfoCircleIcon,
  NewProcessIcon,
  UnknownIcon
} from '@patternfly/react-icons';
import type { SVGIconProps } from '@patternfly/react-icons/dist/js/createIcon';
import { getName } from '../utils/RateIntervals';
import { PFColors } from 'components/Pf/PfColors';
import { calculateErrorRate } from './ErrorRate';
import type { ToleranceConfig } from './ServerConfig';
import { serverConfig } from '../config';
import type { HealthAnnotationType } from './HealthAnnotation';
import type { NamespaceStatus } from './NamespaceInfo';
import { formatTrafficStatusLastDuration, t } from 'utils/I18nUtils';

interface HealthConfig {
  items: HealthItem[];
  statusConfig?: HealthItemConfig;
}

export const enum HealthItemType {
  TRAFFIC_STATUS = 'traffic_status',
  POD_STATUS = 'pod_status'
}

export interface HealthItem {
  children?: HealthSubItem[];
  durationLabel?: string;
  scaledToZero?: boolean;
  status: Status;
  text?: string;
  title: string;
  type: HealthItemType;
}

// CalculatedHealthStatus represents the pre-calculated health status from the backend
// When present, this should be used instead of client-side calculation
export interface CalculatedHealthStatus {
  errorRatio?: number; // Error ratio as percentage (0-100)
  status: string; // "Healthy", "Degraded", "Failure", "Not Ready", "NA"
}

// Map backend status string to frontend Status object
export const statusFromString = (statusStr: string): Status => {
  switch (statusStr) {
    case 'Healthy':
      return HEALTHY;
    case 'Degraded':
      return DEGRADED;
    case 'Failure':
      return FAILURE;
    case 'Not Ready':
      return NOT_READY;
    case 'NA':
    default:
      return NA;
  }
};

export interface HealthItemConfig {
  status: Status;
  text?: string;
  threshold?: ToleranceConfig;
  title: string;
  value: number;
}

export interface HealthSubItem {
  scaledToZero?: boolean;
  status: Status;
  text: string;
  value?: number;
}

export interface WorkloadStatus {
  availableReplicas: number;
  currentReplicas: number;
  desiredReplicas: number;
  name: string;
  syncedProxies: number;
}

export interface AppHealthResponse {
  requests: RequestHealth;
  workloadStatuses: WorkloadStatus[];
}

export interface WorkloadHealthResponse {
  requests: RequestHealth;
  workloadStatus: WorkloadStatus;
}

export const getHealthItemDisplayTitle = (item: HealthItem): string => {
  if (item.type === HealthItemType.TRAFFIC_STATUS) {
    if (item.durationLabel) {
      return formatTrafficStatusLastDuration(item.durationLabel);
    }

    return t('Traffic Status');
  }

  if (item.type === HealthItemType.POD_STATUS) {
    return t('Pod Status');
  }

  return item.title;
};

export const formatHealthSubItemText = (sub: HealthSubItem): string => {
  if (sub.scaledToZero) {
    return `${sub.text}: ${t('Scaled to 0')}`;
  }

  if (sub.text === 'Inbound' || sub.text === 'Outbound') {
    const direction = t(sub.text);

    if (!sub.value || sub.status === NA) {
      return t('{{direction}}: {{message}}', { direction, message: t('No requests') });
    }

    return t('{{direction}}: {{percent}}%', { direction, percent: sub.value.toFixed(2) });
  }

  return sub.text;
};

/*
RequestType interface
- where the structure is type {<protocol>: {<code>:value ...} ...}

Example: { "http": {"200": 2, "404": 1 ...} ... }
*/
export interface RequestType {
  [key: string]: { [key: string]: number };
}

export interface RequestHealth {
  healthAnnotations: HealthAnnotationType;
  inbound: RequestType;
  outbound: RequestType;
}

// Valid health status IDs that match backend HealthStatus values
export type HealthStatusId = 'Healthy' | 'Degraded' | 'Failure' | 'Not Ready' | 'NA';

export interface Status {
  className: string;
  color: string;
  icon: React.ComponentClass<SVGIconProps>;
  id: HealthStatusId | 'Info'; // 'Info' is used for validation/proxy status display, not health
  name: string;
  priority: number;
  status: string;
}

export interface ProxyStatus {
  CDS: string;
  EDS: string;
  LDS: string;
  RDS: string;
}

export const FAILURE: Status = {
  className: 'icon-failure',
  color: PFColors.Danger,
  icon: ExclamationCircleIcon,
  id: 'Failure',
  name: t('Failure'),
  priority: 4,
  status: 'danger'
};

export const DEGRADED: Status = {
  className: 'icon-degraded',
  color: PFColors.Warning,
  icon: ExclamationTriangleIcon,
  id: 'Degraded',
  name: t('Degraded'),
  priority: 3,
  status: 'warning'
};

export const INFO: Status = {
  className: 'icon-info',
  color: PFColors.Info,
  icon: InfoCircleIcon,
  id: 'Info',
  name: t('Info'),
  priority: 2,
  status: 'info'
};

// Keep this status for historical health samples and older health responses.
export const NOT_READY: Status = {
  className: 'icon-idle',
  color: PFColors.Custom,
  icon: NewProcessIcon,
  id: 'Not Ready',
  name: t('Not Ready'),
  priority: 2,
  status: 'custom'
};

export const HEALTHY: Status = {
  className: 'icon-healthy',
  color: PFColors.Success,
  icon: CheckCircleIcon,
  id: 'Healthy',
  name: t('Healthy'),
  priority: 1,
  status: 'success'
};

export const NA: Status = {
  className: 'icon-na',
  color: PFColors.Color200,
  icon: UnknownIcon,
  id: 'NA',
  name: t('n/a'),
  priority: 0,
  status: 'custom'
};

interface Thresholds {
  degraded: number;
  failure: number;
  unit: string;
}

export interface ThresholdStatus {
  status: Status;
  value: number;
  violation?: string;
}

export const POD_STATUS = 'pod_status';

// Use -1 rather than NaN to allow straigthforward comparison
export const RATIO_NA = -1;

export const ratioCheck = (
  availableReplicas: number,
  currentReplicas: number,
  desiredReplicas: number,
  syncedProxies: number
): Status => {
  if (desiredReplicas === 0) {
    return HEALTHY;
  }

  /*
   DEGRADED STATE
  */
  // When a workload has available pods but less than desired defined by user it should be marked as degraded
  if (
    desiredReplicas > 0 &&
    currentReplicas > 0 &&
    availableReplicas > 0 &&
    (currentReplicas < desiredReplicas || availableReplicas < desiredReplicas)
  ) {
    return DEGRADED;
  }

  /*
     FAILURE STATE
  */
  // When availableReplicas is 0 but user has marked a desired > 0, that's an error condition
  if (desiredReplicas > 0 && availableReplicas === 0) {
    return FAILURE;
  }

  // Pending Pods means problems
  if (desiredReplicas === availableReplicas && availableReplicas !== currentReplicas) {
    return FAILURE;
  }

  // When there are proxies that are not sync, degrade
  if (syncedProxies >= 0 && syncedProxies < desiredReplicas) {
    return DEGRADED;
  }

  /*
     HEALTHY STATE
  */
  if (
    desiredReplicas === currentReplicas &&
    currentReplicas === availableReplicas &&
    availableReplicas === desiredReplicas
  ) {
    return HEALTHY;
  }

  // Other combination could mean a degraded situation
  return DEGRADED;
};

export const proxyStatusMessage = (syncedProxies: number, desiredReplicas: number): string => {
  let msg = '';
  if (syncedProxies < desiredReplicas) {
    const unsynced = desiredReplicas - syncedProxies;
    msg = ` (${unsynced} ${unsynced !== 1 ? 'proxies' : 'proxy'} unsynced)`;
  }
  return msg;
};

export const hasProxyStatusInfoSeverity = (status: ProxyStatus): boolean => {
  return (
    isProxyStatusComponentSyncedOrIgnored(status.CDS) &&
    isProxyStatusComponentSyncedOrIgnored(status.EDS) &&
    isProxyStatusComponentSyncedOrIgnored(status.LDS) &&
    isProxyStatusComponentSyncedOrIgnored(status.RDS) &&
    !isProxyStatusSynced(status)
  );
};

export const isProxyStatusSynced = (status: ProxyStatus): boolean => {
  return (
    isProxyStatusComponentSynced(status.CDS) &&
    isProxyStatusComponentSynced(status.EDS) &&
    isProxyStatusComponentSynced(status.LDS) &&
    isProxyStatusComponentSynced(status.RDS)
  );
};

export const isProxyStatusComponentSynced = (componentStatus: string): boolean => {
  return componentStatus.toLowerCase() === 'synced';
};

export const isProxyStatusComponentSyncedOrIgnored = (componentStatus: string): boolean => {
  return componentStatus.toLowerCase() === 'synced' || componentStatus.toLowerCase() === 'ignored';
};

export const mergeStatus = (s1: Status, s2: Status): Status => {
  return s1.priority > s2.priority ? s1 : s2;
};

export const ascendingThresholdCheck = (value: number, thresholds: Thresholds): ThresholdStatus => {
  if (value > 0) {
    // failure: 0 is a valid threshold (docs: value >= FAILURE → Failure), same as
    // business/health_calculator.go applyThresholds.
    if (value >= thresholds.failure) {
      return {
        value: value,
        status: FAILURE,
        violation: `${value.toFixed(2)}${thresholds.unit}>=${thresholds.failure}${thresholds.unit}`
      };
    } else if (value >= thresholds.degraded) {
      return {
        value: value,
        status: DEGRADED,
        violation: `${value.toFixed(2)}${thresholds.unit}>=${thresholds.degraded}${thresholds.unit}`
      };
    }
  }

  return { value: value, status: HEALTHY };
};

export const getRequestErrorsStatus = (ratio: number, tolerance?: ToleranceConfig): ThresholdStatus => {
  if (tolerance && ratio >= 0) {
    const thresholds = {
      degraded: tolerance.degraded,
      failure: tolerance.failure,
      unit: '%'
    };

    return ascendingThresholdCheck(100 * ratio, thresholds);
  }

  return {
    value: RATIO_NA,
    status: NA
  };
};

export const getRequestErrorsSubItem = (thresholdStatus: ThresholdStatus, prefix: string): HealthSubItem => {
  return {
    status: thresholdStatus.status,
    text: prefix,
    value: thresholdStatus.status === NA ? 0 : thresholdStatus.value
  };
};

export const isRequestHealthNotEmpty = (requests: RequestHealth): boolean => {
  return (
    requests &&
    (Object.keys(requests.inbound).length > 0 ||
      Object.keys(requests.outbound).length > 0 ||
      Object.keys(requests.healthAnnotations).length > 0)
  );
};

export abstract class Health {
  // Optional pre-calculated status from the backend
  public backendStatus?: CalculatedHealthStatus;

  constructor(
    public health: HealthConfig,
    backendStatus?: CalculatedHealthStatus
  ) {
    this.backendStatus = backendStatus;
  }

  // Returns the health status calculated by the backend.
  // If no backend status is available, returns NA.
  getStatus(): Status {
    if (this.backendStatus?.status) {
      return statusFromString(this.backendStatus.status);
    }
    return NA;
  }

  getStatusConfig(): ToleranceConfig | undefined {
    // Check if the config applied is the kiali defaults one
    const tolConfDefault = serverConfig.healthConfig.rate[serverConfig.healthConfig.rate.length - 1].tolerance;

    for (const tol of tolConfDefault) {
      // Check if the tolerance applied is one of kiali defaults
      if (this.health.statusConfig && tol === this.health.statusConfig.threshold) {
        // In the case is a kiali's default return undefined
        return undefined;
      }
    }

    // Otherwise return the threshold configuration that kiali used to calculate the status
    return this.health.statusConfig?.threshold;
  }

  getTrafficStatus(): HealthItem | undefined {
    for (let i = 0; i < this.health.items.length; i++) {
      const item = this.health.items[i];

      if (item.type === HealthItemType.TRAFFIC_STATUS) {
        return item;
      }
    }

    return undefined;
  }

  getWorkloadStatus(): HealthItem | undefined {
    for (let i = 0; i < this.health.items.length; i++) {
      const item = this.health.items[i];

      if (item.type === HealthItemType.POD_STATUS) {
        return item;
      }
    }

    return undefined;
  }
}

export const getHealthStatusLabel = (health: Health, status = health.getStatus()): string =>
  status === HEALTHY && health.getWorkloadStatus()?.scaledToZero ? t('Scaled to 0') : status.name;

interface HealthContext {
  hasAmbient?: boolean;
  hasSidecar?: boolean;
  rateInterval: number;
}

const emptyRequestHealth = (): RequestHealth => ({ inbound: {}, outbound: {}, healthAnnotations: {} });

const workloadReplicaItem = (workload: WorkloadStatus, status: Status, proxyMessage = ''): HealthSubItem => {
  const scaledToZero = workload.desiredReplicas === 0;

  return {
    scaledToZero,
    status,
    text: scaledToZero
      ? workload.name
      : `${workload.name}: ${workload.availableReplicas} / ${workload.desiredReplicas}${proxyMessage}`
  };
};

export class ServiceHealth extends Health {
  constructor(
    ns: string,
    srv: string,
    public requests: RequestHealth,
    ctx: HealthContext,
    backendStatus?: CalculatedHealthStatus
  ) {
    super(ServiceHealth.computeItems(ns, srv, requests, ctx), backendStatus);
  }

  public static fromJson = (ns: string, srv: string, json: any, ctx: HealthContext): ServiceHealth =>
    new ServiceHealth(ns, srv, json.requests ?? emptyRequestHealth(), ctx, json.status);

  private static computeItems(ns: string, srv: string, requests: RequestHealth, ctx: HealthContext): HealthConfig {
    const items: HealthItem[] = [];
    let statusConfig: HealthItemConfig | undefined = undefined;

    // hasAmbient and hasSidecars can be false, but still health requests have info
    if (ctx.hasSidecar || ctx.hasAmbient || isRequestHealthNotEmpty(requests)) {
      // Request errors
      const reqError = calculateErrorRate(ns, srv, 'service', requests);
      const globalStatus = reqError.errorRatio.global.status;

      const item: HealthItem = {
        type: HealthItemType.TRAFFIC_STATUS,
        durationLabel: getName(ctx.rateInterval).toLowerCase(),
        status: globalStatus.status,
        title: '',
        children: [
          {
            text: 'Inbound',
            status: globalStatus.status,
            value: globalStatus.status === NA ? 0 : globalStatus.value
          }
        ]
      };

      items.push(item);

      statusConfig = {
        title: '',
        status: reqError.errorRatio.global.status.status,
        threshold: reqError.errorRatio.global.toleranceConfig,
        value: reqError.errorRatio.global.status.value
      };
    } else {
      items.push({
        type: HealthItemType.TRAFFIC_STATUS,
        status: NA,
        text: NA.name,
        title: ''
      });
    }
    return { items, statusConfig };
  }
}

export class AppHealth extends Health {
  constructor(
    ns: string,
    app: string,
    workloadStatuses: WorkloadStatus[],
    public requests: RequestHealth,
    ctx: HealthContext,
    backendStatus?: CalculatedHealthStatus
  ) {
    super(AppHealth.computeItems(ns, app, workloadStatuses, requests, ctx), backendStatus);
  }

  public static fromJson = (ns: string, app: string, json: any, ctx: HealthContext): AppHealth =>
    new AppHealth(ns, app, json.workloadStatuses ?? [], json.requests ?? emptyRequestHealth(), ctx, json.status);

  private static computeItems(
    ns: string,
    app: string,
    workloadStatuses: WorkloadStatus[],
    requests: RequestHealth,
    ctx: HealthContext
  ): HealthConfig {
    const items: HealthItem[] = [];
    let statusConfig: HealthItemConfig | undefined = undefined;
    {
      // Pods
      const children: HealthSubItem[] = workloadStatuses.map(d => {
        const status = ratioCheck(d.availableReplicas, d.currentReplicas, d.desiredReplicas, d.syncedProxies);
        let proxyMessage = '';

        if (d.syncedProxies >= 0) {
          proxyMessage = proxyStatusMessage(d.syncedProxies, d.desiredReplicas);
        }

        return workloadReplicaItem(d, status, proxyMessage);
      });

      const podsStatus = children.map(i => i.status).reduce((prev, cur) => mergeStatus(prev, cur), NA);

      const item: HealthItem = {
        type: HealthItemType.POD_STATUS,
        scaledToZero: children.length > 0 && children.every(child => child.scaledToZero),
        status: podsStatus,
        title: '',
        children: children
      };

      items.push(item);
    }

    // Request errors
    // hasAmbient and hasSidecars can be false, but still health requests have info
    if (ctx.hasSidecar || ctx.hasAmbient || isRequestHealthNotEmpty(requests)) {
      const reqError = calculateErrorRate(ns, app, 'app', requests);
      const reqIn = reqError.errorRatio.inbound.status;
      const reqOut = reqError.errorRatio.outbound.status;
      const both = mergeStatus(reqIn.status, reqOut.status);

      const item: HealthItem = {
        type: HealthItemType.TRAFFIC_STATUS,
        durationLabel: getName(ctx.rateInterval).toLowerCase(),
        status: both,
        title: '',
        children: [getRequestErrorsSubItem(reqIn, 'Inbound'), getRequestErrorsSubItem(reqOut, 'Outbound')]
      };

      statusConfig = {
        title: '',
        status: reqError.errorRatio.global.status.status,
        threshold: reqError.errorRatio.global.toleranceConfig,
        value: reqError.errorRatio.global.status.value
      };

      items.push(item);
    }

    return { items, statusConfig };
  }
}

export class WorkloadHealth extends Health {
  constructor(
    ns: string,
    workload: string,
    workloadStatus: WorkloadStatus | undefined,
    public requests: RequestHealth,
    ctx: HealthContext,
    backendStatus?: CalculatedHealthStatus
  ) {
    super(WorkloadHealth.computeItems(ns, workload, workloadStatus, requests, ctx), backendStatus);
  }

  public static fromJson = (ns: string, workload: string, json: any, ctx: HealthContext): WorkloadHealth =>
    new WorkloadHealth(
      ns,
      workload,
      json.workloadStatus ?? undefined,
      json.requests ?? emptyRequestHealth(),
      ctx,
      json.status
    );

  private static computeItems(
    ns: string,
    workload: string,
    workloadStatus: WorkloadStatus | undefined,
    requests: RequestHealth,
    ctx: HealthContext
  ): HealthConfig {
    const items: HealthItem[] = [];
    let statusConfig: HealthItemConfig | undefined = undefined;

    if (workloadStatus) {
      // Pods
      const podsStatus = ratioCheck(
        workloadStatus.availableReplicas,
        workloadStatus.currentReplicas,
        workloadStatus.desiredReplicas,
        workloadStatus.syncedProxies
      );

      const item: HealthItem = {
        type: HealthItemType.POD_STATUS,
        scaledToZero: workloadStatus.desiredReplicas === 0,
        status: podsStatus,
        title: '',
        children: [workloadReplicaItem(workloadStatus, podsStatus)]
      };

      if (podsStatus !== NA && podsStatus !== HEALTHY) {
        item.children = [
          {
            status: podsStatus,
            text: String(
              `${workloadStatus.desiredReplicas} desired pod${workloadStatus.desiredReplicas !== 1 ? 's' : ''}`
            )
          },
          {
            status: podsStatus,
            text: String(
              `${workloadStatus.currentReplicas} current pod${workloadStatus.currentReplicas !== 1 ? 's' : ''}`
            )
          },
          {
            status: podsStatus,
            text: String(
              `${workloadStatus.availableReplicas} available pod${workloadStatus.availableReplicas !== 1 ? 's' : ''}`
            )
          }
        ];

        if (workloadStatus.syncedProxies >= 0) {
          item.children.push({
            status: podsStatus,
            text: String(
              `${workloadStatus.syncedProxies} synced prox${workloadStatus.availableReplicas !== 1 ? 'ies' : 'y'}`
            )
          });
        }
      }

      items.push(item);
    }

    // Request errors
    // hasAmbient and hasSidecars can be false, but still health requests have info
    if (ctx.hasSidecar || ctx.hasAmbient || isRequestHealthNotEmpty(requests)) {
      const reqError = calculateErrorRate(ns, workload, 'workload', requests);
      const reqIn = reqError.errorRatio.inbound.status;
      const reqOut = reqError.errorRatio.outbound.status;
      const both = mergeStatus(reqIn.status, reqOut.status);

      const item: HealthItem = {
        type: HealthItemType.TRAFFIC_STATUS,
        durationLabel: getName(ctx.rateInterval).toLowerCase(),
        status: both,
        title: '',
        children: [getRequestErrorsSubItem(reqIn, 'Inbound'), getRequestErrorsSubItem(reqOut, 'Outbound')]
      };

      items.push(item);

      statusConfig = {
        title: '',
        status: reqError.errorRatio.global.status.status,
        threshold: reqError.errorRatio.global.toleranceConfig,
        value: reqError.errorRatio.global.status.value
      };
    }

    return { items, statusConfig };
  }
}

export const healthNotAvailable = (): AppHealth => {
  return new AppHealth(
    '',
    '',
    [],
    { inbound: {}, outbound: {}, healthAnnotations: {} },
    { rateInterval: 60, hasSidecar: true, hasAmbient: false }
  );
};

export type NamespaceAppHealth = { [app: string]: AppHealth };
export type NamespaceServiceHealth = { [service: string]: ServiceHealth };
export type NamespaceWorkloadHealth = { [workload: string]: WorkloadHealth };

// Pre-aggregated status fields from backend (always present when UI and backend are paired).
export type NamespaceHealth = {
  appHealth: NamespaceAppHealth;
  serviceHealth: NamespaceServiceHealth;
  statusApp: NamespaceStatus;
  statusService: NamespaceStatus;
  statusWorkload: NamespaceStatus;
  workloadHealth: NamespaceWorkloadHealth;
  worstStatus: string;
};

export type WithAppHealth<T> = T & { health: AppHealth };
export type WithServiceHealth<T> = T & { health: ServiceHealth };
export type WithWorkloadHealth<T> = T & { health: WorkloadHealth };

export type WithHealth<T> = WithAppHealth<T> | WithServiceHealth<T> | WithWorkloadHealth<T>;
export const hasHealth = <T>(val: T): val is WithHealth<T> => !!val['health'];

export interface NamespaceHealthQuery {
  queryTime?: string;
  rateInterval?: string;
  type: string;
}
