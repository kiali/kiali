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
import type { ParsedTroubleshootingTarget } from './partitionTroubleshooting';

export type TroubleshootingResourceLink = {
  dataTest: string;
  label: string;
  to: string;
};

export type TroubleshootingLinkOptions = {
  duration?: number;
  refresh?: number;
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

/**
 * Resolves a details-page link for a troubleshooting problem's affected resource.
 * Returns standalone Kiali routes; OSSMC rewrites them via plugin `resolveConsoleUrl`.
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
      to: GetIstioObjectUrl(name, namespace, { Group: group, Kind: kind, Version: version }, cluster)
    };
  }

  const { badgeKey, k8sKind, name, namespace, resourceType } = parsed;
  if (resourceType === 'observability' || (badgeKey && OBSERVABILITY_BADGE_KEYS.has(badgeKey))) {
    return {
      dataTest: 'ai-troubleshooting-view-mesh',
      label: t('View Mesh'),
      to: observabilityMeshLink(options)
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
        to: withTimeParams(href, options)
      };
    }
    case 'Service':
      if (!namespace) {
        return undefined;
      }
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: t('View Service'),
        to: withTimeParams(getServiceURL(name, namespace, cluster), options)
      };
    case 'App':
      if (!namespace) {
        return undefined;
      }
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: t('View Application'),
        to: applicationLink(name, namespace, cluster, options)
      };
    case 'Namespace':
      return {
        dataTest: 'ai-troubleshooting-view-resource',
        label: t('View Namespace'),
        to: withTimeParams(getNamespaceDetailUrl({ cluster, name }), options)
      };
    default:
      return undefined;
  }
};
