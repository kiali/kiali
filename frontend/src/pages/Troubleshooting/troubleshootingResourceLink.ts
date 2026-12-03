import { URLParam } from 'app/History';
import { GetIstioObjectUrl } from 'components/Link/IstioObjectLink';
import { getServiceURL } from 'components/Link/ServiceLink';
import { getWorkloadLink } from 'components/Link/WorkloadLink';
import { config, Paths } from 'config';
import { isMultiCluster } from 'config/ServerConfig';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { GraphLayout } from 'types/Graph';
import { t } from 'utils/I18nUtils';
import { getNamespaceDetailUrl } from 'utils/NamespaceUtils';
import { isOSSMC, OSSM_CONSOLE } from 'utils/NavigationUtils';
import type { ParsedTroubleshootingTarget } from './partitionTroubleshooting';

export type TroubleshootingResourceLink = {
  dataTest: string;
  label: string;
  to: string;
};

export type TroubleshootingLinkOptions = {
  duration?: number;
  isOssmc?: boolean;
  refresh?: number;
};

const KIND_TO_K8S_RESOURCE: Record<string, string> = {
  CronJob: 'cronjobs',
  DaemonSet: 'daemonsets',
  Deployment: 'deployments',
  DeploymentConfig: 'deploymentconfigs',
  Job: 'jobs',
  Pod: 'pods',
  ReplicaSet: 'replicasets',
  StatefulSet: 'statefulsets'
};

const OBSERVABILITY_BADGE_KEYS = new Set(['Grafana', 'MetricStore', 'Perses', 'TraceStore']);

const timeValues = (options?: TroubleshootingLinkOptions): { duration: number; refresh: number } => ({
  duration: options?.duration ?? config.toolbar.defaultDuration,
  refresh: options?.refresh ?? config.toolbar.defaultRefreshInterval
});

const appendQuery = (path: string, extra: Record<string, string | number | undefined>): string => {
  const queryIndex = path.indexOf('?');
  const base = queryIndex === -1 ? path : path.slice(0, queryIndex);
  const params = new URLSearchParams(queryIndex === -1 ? '' : path.slice(queryIndex + 1));
  Object.entries(extra).forEach(([key, value]) => {
    if (value !== undefined && value !== '') {
      params.set(key, String(value));
    }
  });
  const query = params.toString();
  return query ? `${base}?${query}` : base;
};

const withTimeParams = (path: string, options?: TroubleshootingLinkOptions): string => {
  const { duration, refresh } = timeValues(options);
  return appendQuery(path, { [URLParam.DURATION]: duration, [URLParam.REFRESH_INTERVAL]: refresh });
};

const applicationLink = (
  name: string,
  namespace: string,
  cluster: string | undefined,
  options?: TroubleshootingLinkOptions
): string =>
  withTimeParams(
    appendQuery(`/namespaces/${namespace}/${Paths.APPLICATIONS}/${name}`, {
      [URLParam.CLUSTERNAME]: isMultiCluster ? cluster : undefined
    }),
    options
  );

const observabilityMeshLink = (options?: TroubleshootingLinkOptions): string =>
  withTimeParams(`/${Paths.MESH}?${URLParam.MESH_KIALI}=true&${URLParam.MESH_LAYOUT}=${GraphLayout.Dagre}`, options);

const inOssmc = (options?: TroubleshootingLinkOptions): boolean => options?.isOssmc ?? isOSSMC();

/**
 * Maps a standalone Kiali path to the OpenShift Console URL used by OSSMC.
 * Mirrors plugin `resolveConsoleUrl` for the troubleshooting destinations.
 */
export const toOssmcConsoleUrl = (kialiUrl: string): string => {
  const queryIndex = kialiUrl.indexOf('?');
  const path = queryIndex > -1 ? kialiUrl.slice(0, queryIndex) : kialiUrl;
  const urlParams = new URLSearchParams(queryIndex > -1 ? kialiUrl.slice(queryIndex + 1) : '');

  const withParams = (nextPath: string, params: URLSearchParams = urlParams): string => {
    if (nextPath.startsWith('/k8s/')) {
      params.delete(URLParam.DURATION);
      params.delete(URLParam.REFRESH_INTERVAL);
      params.delete('type');
    }
    const query = params.toString();
    return query ? `${nextPath}?${query}` : nextPath;
  };

  if (path.startsWith('/graph/namespaces') || path === '/graph') {
    return withParams(`/${OSSM_CONSOLE}/graph`);
  }
  if (path.startsWith('/mesh')) {
    return withParams(path.replace(/^\/mesh/, `/${OSSM_CONSOLE}/mesh`));
  }
  if (path.startsWith('/overview')) {
    return withParams(path.replace(/^\/overview/, `/${OSSM_CONSOLE}/overview`));
  }
  if (path.startsWith('/applications')) {
    return withParams(path.replace(/^\/applications/, `/${OSSM_CONSOLE}/applications`));
  }

  const nsMatch = path.match(/^\/namespaces\/([^/]+)(?:\/(.*))?$/);
  if (!nsMatch) {
    return kialiUrl;
  }

  const namespace = nsMatch[1];
  const rest = nsMatch[2] ?? '';

  if (rest.startsWith('applications/')) {
    const application = rest.slice('applications/'.length);
    if (!application) {
      return `/${OSSM_CONSOLE}/applications?namespaces=${namespace}`;
    }
    return withParams(`/${OSSM_CONSOLE}/applications/${namespace}/${application}`);
  }

  if (rest.startsWith('workloads/')) {
    const workload = rest.slice('workloads/'.length);
    if (!workload) {
      return `/${OSSM_CONSOLE}/workloads?namespaces=${namespace}`;
    }
    const kind = urlParams.get('type') ?? 'Deployment';
    const k8sResource = KIND_TO_K8S_RESOURCE[kind] ?? 'deployments';
    urlParams.delete('type');
    return withParams(`/k8s/ns/${namespace}/${k8sResource}/${workload}/${OSSM_CONSOLE}`, urlParams);
  }

  if (rest.startsWith('services/')) {
    const service = rest.slice('services/'.length);
    if (!service) {
      return `/${OSSM_CONSOLE}/services?namespaces=${namespace}`;
    }
    return withParams(`/k8s/ns/${namespace}/services/${service}/${OSSM_CONSOLE}`);
  }

  if (rest.startsWith('istio/')) {
    const parts = rest.split('/');
    if (parts.length >= 5) {
      const [, group, version, kind, name] = parts;
      return withParams(`/k8s/ns/${namespace}/${group}~${version}~${kind}/${name}/${OSSM_CONSOLE}`);
    }
    return `/${OSSM_CONSOLE}/istio`;
  }

  if (!rest) {
    return withParams(`/k8s/cluster/projects/${namespace}/${OSSM_CONSOLE}`);
  }

  return kialiUrl;
};

const localizeUrl = (kialiUrl: string, options?: TroubleshootingLinkOptions): string =>
  inOssmc(options) ? toOssmcConsoleUrl(kialiUrl) : kialiUrl;

/**
 * Resolves a details-page link for a troubleshooting problem's affected resource.
 * Paths are Kiali routes, rewritten for OSSMC when running in the plugin.
 */
export const getTroubleshootingResourceLink = (
  problem: TroubleshootingProblem,
  parsed: ParsedTroubleshootingTarget,
  options?: TroubleshootingLinkOptions
): TroubleshootingResourceLink | undefined => {
  const { cluster } = problem;

  if (problem.istioObject) {
    const { group, kind, name, namespace, version } = problem.istioObject;
    return {
      dataTest: 'ai-troubleshooting-view-resource',
      label: t('View IstioObject'),
      to: localizeUrl(
        GetIstioObjectUrl(name, namespace, { Group: group, Kind: kind, Version: version }, cluster),
        options
      )
    };
  }

  const { badgeKey, k8sKind, name, namespace, resourceType } = parsed;
  if (resourceType === 'observability' || (badgeKey && OBSERVABILITY_BADGE_KEYS.has(badgeKey))) {
    return {
      dataTest: 'ai-troubleshooting-view-mesh',
      label: t('View Mesh'),
      to: localizeUrl(observabilityMeshLink(options), options)
    };
  }

  if (!badgeKey || !name) {
    return undefined;
  }

  switch (badgeKey) {
    case 'Workload':
    case 'Pod': {
      if (!namespace) {
        return undefined;
      }
      const type = k8sKind ?? (badgeKey === 'Pod' ? 'Pod' : undefined);
      const href = getWorkloadLink(name, namespace, cluster, type ? `type=${encodeURIComponent(type)}` : undefined);
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: badgeKey === 'Pod' ? t('View Pod') : t('View Workload'),
        to: localizeUrl(withTimeParams(href, options), options)
      };
    }
    case 'Service':
      if (!namespace) {
        return undefined;
      }
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: t('View Service'),
        to: localizeUrl(withTimeParams(getServiceURL(name, namespace, cluster), options), options)
      };
    case 'App':
      if (!namespace) {
        return undefined;
      }
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: t('View Application'),
        to: localizeUrl(applicationLink(name, namespace, cluster, options), options)
      };
    case 'Namespace':
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: t('View Namespace'),
        to: localizeUrl(withTimeParams(getNamespaceDetailUrl({ cluster, name }), options), options)
      };
    default:
      return undefined;
  }
};
