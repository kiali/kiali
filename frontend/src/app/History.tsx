import { toValidDuration } from '../config/ServerConfig';
import type { BoundsInMilliseconds } from 'types/Common';
import type { RouteObject } from 'react-router';
import { createBrowserRouter, createHashRouter, createMemoryRouter } from 'react-router';

export const createRouter = (routes: RouteObject[], basename?: string): any => {
  const baseName = basename ?? rootBasename;

  return process.env.TEST_RUNNER
    ? createMemoryRouter(routes, { basename: baseName })
    : historyMode === 'hash'
      ? createHashRouter(routes, { basename: baseName })
      : createBrowserRouter(routes, { basename: baseName });
};

export const webRoot = (window as any).WEB_ROOT ?? '/';
export const rootBasename = webRoot !== '/' ? `${webRoot}/console` : '/console';
const historyMode = (window as any).HISTORY_MODE ?? 'browser';

/**
 * Some platforms set a different basename for each page (e.g., Openshift Console)
 * A setHistory method is defined to be able to modify the history basename when user
 * routes to a different page within Kiali in these platforms.
 * This method is not used in standalone Kiali application
 */
export const setRouter = (routes: RouteObject[], basename?: string): void => {
  router = createRouter(routes, basename);
};

let router = createRouter([{ element: <></> }], rootBasename);

const location = {
  getPathname: (): string => {
    return router.state.location.pathname.replace(router.basename, '');
  },

  getSearch: (): string => {
    return router.state.location.search;
  }
};

/**
 * Navigate and commit the route update synchronously. React 18 can defer route
 * rendering when navigate() runs during dropdown/modal unmount; Cypress then
 * sees the URL change while the previous page stays mounted.
 *
 * URL sync helpers (HistoryManager, FilterHelper.setFiltersToURL) use router.navigate
 * without flushSync because they run from lifecycle as well as event handlers.
 */
export const navigateApp = (to: string, opts?: { replace?: boolean }): Promise<void> => {
  return router.navigate(to, { ...opts, flushSync: true });
};

export { router, location };

export enum URLParam {
  AGGREGATOR = 'aggregator',
  BY_LABELS = 'bylbl',
  CLUSTERNAME = 'clusterName',
  DIRECTION = 'direction',
  DISPLAY_MODE = 'displayMode',
  DURATION = 'duration',
  FOCUS_SELECTOR = 'focusSelector',
  FROM = 'from',
  GRAPH_ANIMATION = 'animation',
  GRAPH_BADGE_SECURITY = 'badgeSecurity',
  GRAPH_BADGE_SIDECAR = 'badgeSidecar',
  GRAPH_BADGE_VS = 'badgeVS',
  GRAPH_BOX_CLUSTER = 'boxCluster',
  GRAPH_BOX_NAMESPACE = 'boxNamespace',
  GRAPH_EDGE_LABEL = 'edges',
  GRAPH_EDGE_MODE = 'edgeMode',
  GRAPH_FIND = 'graphFind',
  GRAPH_HIDE = 'graphHide',
  GRAPH_IDLE_EDGES = 'idleEdges',
  GRAPH_IDLE_NODES = 'idleNodes',
  GRAPH_LAYOUT = 'layout',
  GRAPH_NAMESPACE_LAYOUT = 'namespaceLayout',
  GRAPH_OPERATION_NODES = 'operationNodes',
  GRAPH_RANK = 'rank',
  GRAPH_RANK_BY = 'rankBy',
  GRAPH_REPLAY_ACTIVE = 'replayActive',
  GRAPH_REPLAY_INTERVAL = 'replayInterval',
  GRAPH_REPLAY_START = 'replayStart',
  GRAPH_SERVICE_NODES = 'injectServiceNodes',
  GRAPH_TRAFFIC = 'traffic',
  GRAPH_TYPE = 'graphType',
  GRAPH_WAYPOINTS = 'waypoints',
  MESH_FIND = 'meshFind',
  MESH_HIDE = 'meshHide',
  MESH_GATEWAYS = 'meshGateways',
  MESH_KIALI = 'meshKiali',
  MESH_LAYOUT = 'meshLayout',
  MESH_WAYPOINTS = 'meshWaypoints',
  TRACING_ERRORS_ONLY = 'errs',
  TRACING_LIMIT_TRACES = 'limit',
  TRACING_PERCENTILE = 'percentile',
  TRACING_SHOW_SPANS_AVG = 'showSpansAvg',
  TRACING_TRACE_ID = 'traceId',
  TRACING_SPAN_ID = 'spanId',
  NAMESPACES = 'namespaces',
  NAMESPACES_HIDDEN_COLUMNS = 'nshide',
  NAMESPACES_COLUMN_ORDER = 'nsorder',
  SERVICES_HIDDEN_COLUMNS = 'svchide',
  SERVICES_COLUMN_ORDER = 'svcorder',
  APPS_HIDDEN_COLUMNS = 'apphide',
  APPS_COLUMN_ORDER = 'apporder',
  WORKLOADS_HIDDEN_COLUMNS = 'wlhide',
  WORKLOADS_COLUMN_ORDER = 'wlorder',
  TROUBLESHOOTING_HIDDEN_COLUMNS = 'tshide',
  TROUBLESHOOTING_COLUMN_ORDER = 'tsorder',
  OVERVIEW_TYPE = 'otype',
  DIRECTION_TYPE = 'drtype',
  QUANTILES = 'quantiles',
  RANGE_DURATION = 'rangeDuration',
  REFRESH_INTERVAL = 'refresh',
  REPORTER = 'reporter',
  SERVICE_INSIGHTS_METRICS = 'siMetrics',
  SHOW_AVERAGE = 'avg',
  SHOW_IGNORED = 'showIgnored',
  SHOW_SPANS = 'spans',
  SHOW_TRENDLINES = 'trendlines',
  SHOW_WAYPOINT = 'waypoint',
  SHOW_ZTUNNEL = 'ztunnel',
  SORT = 'sort',
  TO = 'to',
  EXPERIMENTAL_FLAGS = 'xflags'
}

export interface URLParamValue {
  name: URLParam;
  value: any;
}

export enum ParamAction {
  APPEND,
  SET
}

export class HistoryManager {
  static setParam = (name: URLParam | string, value: string): void => {
    const urlParams = new URLSearchParams(location.getSearch());
    urlParams.set(name, value);

    void router.navigate(`${location.getPathname()}?${urlParams.toString()}`, { replace: true });
  };

  static getParam = (name: URLParam | string, urlParams?: URLSearchParams): string | undefined => {
    if (!urlParams) {
      urlParams = new URLSearchParams(location.getSearch());
    }

    const p = urlParams.get(name);
    return p !== null ? p : undefined;
  };

  static getNumericParam = (name: URLParam, urlParams?: URLSearchParams): number | undefined => {
    const p = HistoryManager.getParam(name, urlParams);
    return p !== undefined ? Number(p) : undefined;
  };

  static getBooleanParam = (name: URLParam | string, urlParams?: URLSearchParams): boolean | undefined => {
    const p = HistoryManager.getParam(name, urlParams);
    return p !== undefined ? p === 'true' : undefined;
  };

  static deleteParam = (name: URLParam): void => {
    const urlParams = new URLSearchParams(location.getSearch());
    urlParams.delete(name);

    void router.navigate(`${location.getPathname()}?${urlParams.toString()}`, { replace: true });
  };

  static getClusterName = (urlParams?: URLSearchParams): string | undefined => {
    if (!urlParams) {
      urlParams = new URLSearchParams(location.getSearch());
    }

    return urlParams.get(URLParam.CLUSTERNAME) || undefined;
  };

  static getDuration = (urlParams?: URLSearchParams): number | undefined => {
    const duration = HistoryManager.getNumericParam(URLParam.DURATION, urlParams);

    if (duration) {
      return toValidDuration(Number(duration));
    }

    return undefined;
  };

  static getRangeDuration = (urlParams?: URLSearchParams): number | undefined => {
    const rangeDuration = HistoryManager.getNumericParam(URLParam.RANGE_DURATION, urlParams);

    if (rangeDuration) {
      return toValidDuration(Number(rangeDuration));
    }

    return undefined;
  };

  static getRefresh = (urlParams?: URLSearchParams): number | undefined => {
    return HistoryManager.getNumericParam(URLParam.REFRESH_INTERVAL, urlParams);
  };

  static getTimeBounds = (urlParams?: URLSearchParams): BoundsInMilliseconds | undefined => {
    const from = HistoryManager.getNumericParam(URLParam.FROM, urlParams);

    if (from) {
      const to = HistoryManager.getNumericParam(URLParam.TO, urlParams);

      // "to" can be undefined (stands for "now")
      return {
        from: from,
        to: to
      };
    }

    return undefined;
  };
}
