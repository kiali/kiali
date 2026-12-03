import { expect, type Locator } from '@playwright/test';
import { BasePage } from './BasePage';
import { linkSelector } from '../utils/linkSelector';
import { gotoConsolePage } from '../utils/navigation';
import { kialiUrl } from '../utils/kialiUrl';
import { kubectlExec } from '../utils/kubectl';
import { waitForLoadingComplete } from '../utils/transition';
import { expectGraphTopology, readGraphTopology, scaleGraphBy } from '../utils/graphTopology';
import { GraphNode, graphHasWaypointInCluster, waypointVisibleGraphQuery } from '../utils/waypointHelpers';
import { EdgeAttr, NodeAttr, select, selectAnd, selectOr } from '../utils/graphSelect';

const DISPLAY_OPTION_IDS: Record<string, string> = {
  'cluster boxes': 'boxByCluster',
  'idle edges': 'filterIdleEdges',
  'idle nodes': 'filterIdleNodes',
  'missing sidecars': 'filterSidecars',
  'namespace boxes': 'boxByNamespace',
  'operation nodes': 'filterOperationNodes',
  rank: 'rank',
  'service nodes': 'filterServiceNodes',
  security: 'filterSecurity',
  'traffic animation': 'filterTrafficAnimation',
  'virtual services': 'filterVS',
  'waypoint proxies': 'filterWaypoints'
};

const WIZARD_TITLES: Record<string, string> = {
  request_routing: 'Request Routing',
  fault_injection: 'Fault Injection',
  traffic_shifting: 'Traffic Shifting',
  tcp_traffic_shifting: 'TCP Traffic Shifting',
  request_timeouts: 'Request Timeouts'
};

const VIEW_ONLY_TOOLTIP = 'No user permission or Kiali in view-only mode';

const GRAPH_TYPE_LABELS: Record<string, string> = {
  APP: 'App',
  SERVICE: 'Service',
  VERSIONED_APP: 'Versioned app',
  WORKLOAD: 'Workload'
};

/** PF TopologyControlBar sets ariaLabel on custom buttons; id is not always on the <button> element. */
const TOOLBAR_BUTTON_NAMES: Record<string, string> = {
  legend: 'Legend',
  'reset-view': 'Reset View',
  toolbar_edge_mode_none: 'Hide All Edges',
  toolbar_edge_mode_unhealthy: 'Hide Healthy Edges',
  toolbar_layout_breadth_first: 'Breadth First - non-boxing layout',
  toolbar_layout_concentric: 'Concentric - non-boxing layout',
  toolbar_layout_dagre: 'Dagre - boxing layout',
  toolbar_layout_grid: 'Grid - non-boxing layout'
};

type GraphCacheMetrics = {
  graphCacheEvictions: number;
  graphCacheHits: number;
  graphCacheMisses: number;
};

export class GraphPage extends BasePage {
  /**
   * Visit graph with prometheus.enabled=false mocked via the config API route.
   * Waits for the mocked /api/config response (same as the old intercept + wait pattern)
   * so serverConfig is applied before asserting the empty state.
   */
  async openWithPrometheusDisabled(): Promise<void> {
    await this.page.route('**/api/config', async route => {
      const response = await route.fetch();
      const body = await response.json();
      body.prometheus = {
        ...body.prometheus,
        enabled: false,
        disabledReason: ''
      };
      await route.fulfill({ response, json: body });
    });

    const configResponse = this.page.waitForResponse(
      response => response.url().includes('/api/config') && response.request().method() === 'GET' && response.ok()
    );
    await this.page.goto(kialiUrl('/console/graph/namespaces?refresh=0'));
    await configResponse;
    await waitForLoadingComplete(this.page);
  }

  async expectPrometheusDisabledEmptyState(): Promise<void> {
    await expect(this.page.locator('#empty-graph-prometheus-disabled')).toBeVisible();
  }

  async graphNamespaces(namespaces: string, refresh = '0', duration?: string): Promise<void> {
    const query: Record<string, string> = { refresh, namespaces };
    if (duration) {
      query.duration = duration;
    }
    await gotoConsolePage(this.page, 'graph/namespaces', query);
  }

  async expectGraphLoaded(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      expect(nodes.length).toBeGreaterThan(0);
    });
  }

  private toolbarButton(id: string) {
    const scope = this.page.locator('[data-test="topology-view-pf"]');
    const name = TOOLBAR_BUTTON_NAMES[id];
    if (name) {
      return scope.getByRole('button', { name });
    }
    return scope.locator(`button#${id}`);
  }

  async expectNoNamespaceSelected(): Promise<void> {
    await expect(this.page.locator('#empty-graph-no-namespace')).toBeVisible();
  }

  async expectEmptyGraph(): Promise<void> {
    await expect(this.page.locator('#empty-graph')).toBeVisible();
  }

  async expectNamespaceInSummaryPanel(namespace: string): Promise<void> {
    await expectGraphTopology(this.page, () => {});
    await expect(this.page.locator(`div#summary-panel-graph div#ns-${namespace}`)).toBeVisible();
  }

  async expectSummaryPanelTrafficRate(protocol: 'HTTP' | 'TCP'): Promise<void> {
    const panel = this.page.locator('#summary-panel-graph');
    const labelPattern = protocol === 'HTTP' ? /HTTP \(requests per second\)/ : /TCP Traffic \(bytes per second\)/;
    await expect(panel.getByText(labelPattern)).toBeVisible();
    await expect(panel.getByRole('gridcell').filter({ hasText: /^\d/ }).first()).toBeVisible();
  }

  async openDisplayMenu(): Promise<void> {
    await waitForLoadingComplete(this.page);
    const button = this.page.locator('button#display-settings');
    await expect(button).toBeVisible();
    await expect(button).toBeEnabled();
    if ((await button.getAttribute('aria-expanded')) !== 'true') {
      await button.click();
    }
    await expect(button).toHaveAttribute('aria-expanded', 'true');
  }

  async closeDisplayMenu(): Promise<void> {
    const button = this.page.locator('button#display-settings');
    if ((await button.getAttribute('aria-expanded')) === 'true') {
      await button.click();
    }
  }

  async expectDisplayMenuOpen(): Promise<void> {
    await expect(this.page.locator('button#display-settings')).toHaveAttribute('aria-expanded', 'true');
    await expect(this.page.locator('#graph-display-menu')).toBeAttached();
  }

  async expectDisplayMenuDefaultSettings(): Promise<void> {
    const menu = this.page.locator('#graph-display-menu');
    await expect(menu.locator('input#responseTime')).not.toBeChecked();
    await expect(menu.locator('input#throughput')).not.toBeChecked();
    await expect(menu.locator('input#trafficDistribution')).not.toBeChecked();
    await expect(menu.locator('input#trafficRate')).not.toBeChecked();
    await expect(menu.locator('input#boxByCluster')).toBeChecked();
    await expect(menu.locator('input#boxByNamespace')).toBeChecked();
    await expect(menu.locator('input#filterIdleEdges')).not.toBeChecked();
    await expect(menu.locator('input#filterIdleNodes')).not.toBeChecked();
    await expect(menu.locator('input#filterOperationNodes')).not.toBeChecked();
    await expect(menu.locator('input#rank')).not.toBeChecked();
    await expect(menu.locator('input#filterServiceNodes')).toBeChecked();
    await expect(menu.locator('input#filterTrafficAnimation')).not.toBeChecked();
    await expect(menu.locator('input#filterSidecars')).toBeChecked();
    await expect(menu.locator('input#filterSecurity')).not.toBeChecked();
    await expect(menu.locator('input#filterVS')).toBeChecked();
  }

  async expectGraphReflectsDefaultSettings(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes, edges }) => {
      const edgeElems = edges.map(e => ({ data: e.data }));
      const nodeElems = nodes.map(n => ({ data: n.data }));

      expect(
        selectOr(edgeElems, [
          [{ prop: EdgeAttr.responseTime, op: 'truthy' }],
          [{ prop: EdgeAttr.throughput, op: 'truthy' }]
        ]).length
      ).toBe(0);

      expect(
        selectOr(edgeElems, [
          [{ prop: EdgeAttr.hasTraffic, op: 'falsy' }],
          [{ prop: EdgeAttr.isMTLS, op: '=', val: undefined }]
        ]).length
      ).toBe(0);

      expect(select(nodeElems, { prop: NodeAttr.isBox, op: '=', val: 'app' }).length).toBeGreaterThan(0);
      expect(select(nodeElems, { prop: NodeAttr.nodeType, op: '=', val: 'service' }).length).toBeGreaterThan(0);

      expect(
        selectOr(nodeElems, [
          [{ prop: NodeAttr.isBox, op: '=', val: 'cluster' }],
          [{ prop: NodeAttr.isIdle, op: 'truthy' }],
          [{ prop: NodeAttr.rank, op: 'truthy' }],
          [{ prop: NodeAttr.nodeType, op: '=', val: 'operation' }]
        ]).length
      ).toBe(0);
    });
  }

  async enableEdgeLabels(radioId: string, edgeLabelId: string): Promise<void> {
    const menu = this.page.locator('#graph-display-menu');
    await menu.locator(`input#${edgeLabelId}`).check();
    await menu.locator(`input#${radioId}`).check();
    await waitForLoadingComplete(this.page);
  }

  async setEdgeLabels(edgeLabelId: string, enabled: boolean): Promise<void> {
    const input = this.page.locator('#graph-display-menu').locator(`input#${edgeLabelId}`);
    if (enabled) {
      await input.check();
    } else {
      await input.uncheck();
    }
    await waitForLoadingComplete(this.page);
  }

  async expectEdgeLabelsVisible(edgeLabel: string): Promise<void> {
    await this.expectDisplayOptionChecked(edgeLabel === 'responseTime' ? 'responseTime' : edgeLabel, true);

    let rate = edgeLabel;
    if (edgeLabel === 'trafficDistribution') {
      rate = 'httpPercentReq';
    } else if (edgeLabel === 'trafficRate') {
      rate = 'http';
    }

    await expectGraphTopology(this.page, ({ edges }) => {
      const edgeElems = edges.map(e => ({ data: e.data }));
      expect(select(edgeElems, { prop: rate, op: '>', val: 0 }).length).toBeGreaterThan(0);
    });
  }

  async expectEdgeLabelOptionClosed(edgeLabel: string): Promise<void> {
    await this.expectDisplayOptionChecked(edgeLabel, false);
  }

  async setDisplayOption(optionName: string, enabled: boolean): Promise<void> {
    // expectGraphTopology retries click the page Refresh control while the graph settles,
    // and that outside click closes the Display dropdown — re-open it before use.
    await this.openDisplayMenu();
    const optionId = DISPLAY_OPTION_IDS[optionName.toLowerCase()] ?? optionName;
    const clientOnly = ['filterTrafficAnimation', 'filterSidecars', 'rank'];
    const input = this.page.locator('#graph-display-menu').locator(`input#${optionId}`);
    await expect(input).toBeAttached();

    // No-op when already in the desired state — avoids waiting forever for a graph
    // refetch that will never fire (e.g. waypoint proxies defaults to off).
    const isChecked = await input.isChecked();
    if (enabled === isChecked) {
      return;
    }

    const graphResponse = clientOnly.includes(optionId)
      ? null
      : this.page.waitForResponse(
          response => response.url().includes('/api/namespaces/graph') && response.request().method() === 'GET'
        );

    if (enabled) {
      await input.check();
      if (optionId === 'rank') {
        await this.page.locator('#graph-display-menu input#inboundEdges').check();
      }
    } else {
      await input.uncheck();
    }

    if (graphResponse) {
      // Waypoint proxies (and similar) may apply from already-fetched telemetry without a new GET.
      await Promise.race([graphResponse, waitForLoadingComplete(this.page)]);
    }
    await waitForLoadingComplete(this.page);
  }

  private async expectDisplayOptionChecked(optionId: string, checked: boolean): Promise<void> {
    // Same refresh-closes-the-dropdown hazard as setDisplayOption: re-open the menu so the
    // assertion does not depend on what ran between the caller opening it and now.
    await this.openDisplayMenu();
    const input = this.page.locator('#graph-display-menu').locator(`input#${optionId}`);
    await expect(input).toBeAttached();
    if (checked) {
      await expect(input).toBeChecked();
    } else {
      await expect(input).not.toBeChecked();
    }
    await expect(input).toBeEnabled();
  }

  async expectNoBoxing(boxType: string): Promise<void> {
    const optionId = `boxBy${boxType}`;
    await this.expectDisplayOptionChecked(optionId, false);
    await expectGraphTopology(this.page, ({ nodes }) => {
      const nodeElems = nodes.map(n => ({ data: n.data }));
      expect(select(nodeElems, { prop: NodeAttr.isBox, op: '=', val: boxType.toLowerCase() }).length).toBe(0);
    });
  }

  async expectIdleEdges(action: 'appear' | 'do not appear'): Promise<void> {
    await this.expectDisplayOptionChecked('filterIdleEdges', action === 'appear');
    await expectGraphTopology(this.page, ({ edges }) => {
      const edgeElems = edges.map(e => ({ data: e.data }));
      const numEdges = select(edgeElems, { prop: EdgeAttr.hasTraffic, op: '!=', val: undefined }).length;
      const numIdleEdges = select(edgeElems, { prop: EdgeAttr.hasTraffic, op: '=', val: undefined }).length;
      expect(numEdges).toBeGreaterThan(0);
      if (action === 'appear') {
        expect(numIdleEdges).toBeGreaterThanOrEqual(0);
      } else {
        expect(numIdleEdges).toBe(0);
      }
    });
  }

  async expectIdleNodes(action: 'appear' | 'do not appear'): Promise<void> {
    await this.expectDisplayOptionChecked('filterIdleNodes', action === 'appear');
    if (action === 'do not appear' && (await this.page.locator('#empty-graph').isVisible())) {
      return;
    }
    await expectGraphTopology(this.page, ({ nodes }) => {
      const nodeElems = nodes.map(n => ({ data: n.data }));
      const numNodes = select(nodeElems, { prop: NodeAttr.isIdle, op: 'truthy' }).length;
      if (action === 'appear') {
        expect(numNodes).toBeGreaterThan(0);
      } else {
        expect(numNodes).toBe(0);
      }
    });
  }

  async expectRanks(action: 'appear' | 'do not appear'): Promise<void> {
    await this.expectDisplayOptionChecked('rank', action === 'appear');
    await expectGraphTopology(this.page, ({ nodes }) => {
      const nodeElems = nodes.map(n => ({ data: n.data }));
      const numNodes = select(nodeElems, { prop: NodeAttr.rank, op: '>', val: '0' }).length;
      if (action === 'appear') {
        expect(numNodes).toBeGreaterThan(0);
      } else {
        expect(numNodes).toBe(0);
      }
    });
  }

  async expectNoServiceNodes(): Promise<void> {
    await this.expectDisplayOptionChecked('filterServiceNodes', false);
    await expectGraphTopology(this.page, ({ nodes }) => {
      const nodeElems = nodes.map(n => ({ data: n.data }));
      const count = selectAnd(nodeElems, [
        { prop: NodeAttr.nodeType, op: '=', val: 'service' },
        { prop: NodeAttr.isOutside, op: '=', val: undefined }
      ]).length;
      expect(count).toBe(0);
    });
  }

  async expectSecurity(action: 'appears' | 'does not appear'): Promise<void> {
    await this.expectDisplayOptionChecked('filterSecurity', action === 'appears');
    await expectGraphTopology(this.page, ({ edges }) => {
      const edgeElems = edges.map(e => ({ data: e.data }));
      const numEdges = select(edgeElems, { prop: EdgeAttr.isMTLS, op: '>', val: 0 }).length;
      if (action === 'appears') {
        expect(numEdges).toBeGreaterThan(0);
      } else {
        expect(numEdges).toBe(0);
      }
    });
  }

  async scaleGraphForEdgeTags(): Promise<void> {
    await scaleGraphBy(this.page);
  }

  async expectLockIconFontLoaded(): Promise<void> {
    await this.scaleGraphForEdgeTags();
    const textEl = this.page.locator('g.pf-topology__edge__tag text').first();
    await expect(textEl).toBeVisible();
    const fontFamily = await textEl.evaluate(el => window.getComputedStyle(el).fontFamily);
    const iconFont = fontFamily
      .split(',')
      .map(f => f.trim().replace(/['"]/g, ''))
      .find(f => f.includes('pficon'));
    expect(iconFont).toBeTruthy();
    const fontReady = await this.page.evaluate(font => document.fonts.check(`1rem ${font}`), iconFont!);
    expect(fontReady).toBe(true);
  }

  async expectDisplayClientOption(optionName: string, action: string): Promise<void> {
    const optionId = DISPLAY_OPTION_IDS[optionName.toLowerCase()] ?? optionName;
    const appears = action.startsWith('appear');
    await this.expectDisplayOptionChecked(optionId, appears);
    await expectGraphTopology(this.page, ({ nodes, edges }) => {
      expect(edges.length).toBeGreaterThan(0);
      expect(nodes.length).toBeGreaterThan(0);
    });
  }

  async resetFactoryDefault(): Promise<void> {
    const graphResponse = this.page.waitForResponse(
      response => response.url().includes('/api/namespaces/graph') && response.request().method() === 'GET'
    );
    await this.page.locator('button#graph-factory-reset').click();
    await graphResponse;
    await waitForLoadingComplete(this.page);
  }

  async expectDisplayOptionState(
    optionLabel: string,
    checkedState: 'be checked' | 'not be checked',
    enabledState: 'enabled' | 'disabled'
  ): Promise<void> {
    const optionId =
      optionLabel === 'operation nodes'
        ? 'filterOperationNodes'
        : optionLabel === 'service nodes'
          ? 'filterServiceNodes'
          : optionLabel;
    const input = this.page.locator('#graph-display-menu').locator(`input#${optionId}`);
    if (checkedState === 'be checked') {
      await expect(input).toBeChecked();
    } else {
      await expect(input).not.toBeChecked();
    }
    if (enabledState === 'enabled') {
      await expect(input).toBeEnabled();
    } else {
      await expect(input).toBeDisabled();
    }
  }

  async selectGraphType(graphType: string): Promise<void> {
    const toggle = this.page.locator('button#graph_type_dropdown-toggle');
    const expectedLabel = GRAPH_TYPE_LABELS[graphType];
    if (expectedLabel && (await toggle.textContent())?.includes(expectedLabel)) {
      return;
    }

    const graphResponse = this.page.waitForResponse(
      response => response.url().includes('/api/namespaces/graph') && response.request().method() === 'GET'
    );
    await toggle.click();
    await this.page.locator(`div#graph_type_dropdown button[id="${graphType}"]`).click();
    await graphResponse;
    await waitForLoadingComplete(this.page);
  }

  async expectSingleClusterBoxForBookinfo(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const nodeElems = nodes.map(n => ({ data: n.data }));
      expect(select(nodeElems, { prop: NodeAttr.isBox, op: '=', val: 'cluster' }).length).toBe(0);

      const namespaceBoxes = selectAnd(nodeElems, [
        { prop: NodeAttr.isBox, op: '=', val: 'namespace' },
        { prop: NodeAttr.namespace, op: '=', val: 'bookinfo' }
      ]);
      if (namespaceBoxes.length > 0) {
        expect(namespaceBoxes.length).toBe(1);
        return;
      }

      // Single-namespace bookinfo graphs omit the namespace group wrapper (app/service nodes only).
      expect(select(nodeElems, { prop: NodeAttr.namespace, op: '=', val: 'bookinfo' }).length).toBeGreaterThan(0);
    });
  }

  async openTrafficMenu(): Promise<void> {
    const button = this.page.locator('button#graph-traffic-dropdown');
    await expect(button).toBeEnabled();
    const expanded = await button.getAttribute('aria-expanded');
    if (expanded !== 'true') {
      await button.click();
    }
  }

  async closeTrafficMenu(): Promise<void> {
    const button = this.page.locator('button#graph-traffic-dropdown');
    const expanded = await button.getAttribute('aria-expanded');
    if (expanded === 'true') {
      await button.click();
    }
  }

  async expectTrafficMenuVisible(): Promise<void> {
    await expect(this.page.locator('button#graph-traffic-dropdown')).toHaveAttribute('aria-expanded', 'true');
    await expect(this.page.locator('#graph-traffic-menu')).toBeVisible();
  }

  async expectTrafficMenuHidden(): Promise<void> {
    await expect(this.page.locator('button#graph-traffic-dropdown')).toHaveAttribute('aria-expanded', 'false');
  }

  async disableAllTraffic(): Promise<void> {
    const menu = this.page.locator('#graph-traffic-menu');
    await menu.locator('input#grpc').uncheck();
    await expect(this.page.locator('#loading_kiali_spinner')).toHaveCount(0);
    await menu.locator('input#http').uncheck();
    await expect(this.page.locator('#loading_kiali_spinner')).toHaveCount(0);
    await menu.locator('input#tcp').uncheck();
    await expect(this.page.locator('#loading_kiali_spinner')).toHaveCount(0);
  }

  async setTrafficOption(option: string, enabled: boolean): Promise<void> {
    const input = this.page.locator('#graph-traffic-menu').locator(`input#${option}`);
    if (enabled) {
      await input.check();
    } else {
      await input.uncheck();
    }
    await expect(this.page.locator('#loading_kiali_spinner')).toHaveCount(0);
  }

  async expectNoTraffic(): Promise<void> {
    await expect(this.page.locator('#empty-graph')).toBeVisible();
  }

  async expectTrafficEdgesAtLeast(edgeCount: number): Promise<void> {
    await expectGraphTopology(this.page, ({ edges }) => {
      const trafficEdges = select(
        edges.map(edge => ({ data: edge.data })),
        { prop: EdgeAttr.hasTraffic, op: '!=', val: undefined }
      );
      expect(trafficEdges.length).toBeGreaterThanOrEqual(edgeCount);
    });
  }

  /**
   * Floor for edge counts when the scenario number includes a Prometheus edge.
   * If Prometheus is deployed, accept one fewer edge (same rule as ambient graph steps).
   */
  async expectTrafficEdgesAtLeastIncludingPrometheus(edgeCountIncludingPrometheus: number): Promise<void> {
    const prometheus = kubectlExec('kubectl get deployments -A | grep -c prometheus || true');
    const prometheusCount = parseInt(prometheus.stdout.trim(), 10) || 0;
    const expected = prometheusCount > 0 ? edgeCountIncludingPrometheus - 1 : edgeCountIncludingPrometheus;
    await this.expectTrafficEdgesAtLeast(expected);
  }

  /** Assert a workload-backed node is present or absent in the topology. */
  async expectWorkloadNodeExists(workload: string, exists: boolean): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const matches = select(
        nodes.map(node => ({ data: node.data })),
        { prop: NodeAttr.workload, op: '=', val: workload }
      );
      if (exists) {
        expect(matches.length).toBe(1);
      } else {
        expect(matches.length).toBe(0);
      }
    });
  }

  /** Count visible app/service nodes (excludes boxes / idle wrappers). */
  async expectAppOrServiceNodeCount(count: number): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const visible = nodes.filter(n => {
        const nodeType = n.data?.[NodeAttr.nodeType];
        return nodeType === 'app' || nodeType === 'service';
      });
      expect(visible.length).toBe(count);
    });
  }

  /** Assert a service-backed node is present or absent in the topology. */
  async expectServiceNodeExists(service: string, exists: boolean): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const matches = select(
        nodes.map(node => ({ data: node.data })),
        { prop: NodeAttr.service, op: '=', val: service }
      );
      if (exists) {
        expect(matches.length).toBe(1);
      } else {
        expect(matches.length).toBe(0);
      }
    });
  }

  async expectWorkloadClustersAtLeast(clusterCount: number): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const workloadNodes = nodes.filter(
        node => node.data?.[NodeAttr.nodeType] === 'workload' && node.data?.[NodeAttr.cluster]
      );
      const clusters = new Set(workloadNodes.map(node => node.data?.[NodeAttr.cluster] as string));
      expect(clusters.size, 'Expected workload nodes from multiple clusters').toBeGreaterThanOrEqual(clusterCount);
    });
  }

  /** Assert a waypoint proxy node is visible for the given cluster. */
  async expectWaypointNodeInCluster(
    workload: string,
    cluster: string,
    namespace = 'bookinfo-waypoints'
  ): Promise<void> {
    try {
      await expect(async () => {
        const topology = await readGraphTopology(this.page);
        const uiNodes = topology.nodes.map(n => ({ data: n.data }));
        const found = graphHasWaypointInCluster(uiNodes, workload, cluster, namespace);
        expect(
          found,
          `Expected waypoint "${workload}" visible in UI graph for cluster "${cluster}" (namespace=${namespace})`
        ).toBeTruthy();
      }).toPass({ intervals: [3_000], timeout: 120_000 });
    } catch (e) {
      // Diagnostic only, fired once after the retries are exhausted: distinguish "backend
      // doesn't know the waypoint" from "UI didn't render it". Never satisfies the assertion
      // from the API response — the test guards the display toggle.
      const response = await this.page.request.get(
        kialiUrl(`/api/namespaces/graph?${waypointVisibleGraphQuery(namespace).toString()}`)
      );
      const body = (await response.json().catch(() => null)) as { elements?: { nodes?: GraphNode[] } } | null;
      const apiHasIt = !!body && graphHasWaypointInCluster(body.elements?.nodes ?? [], workload, cluster, namespace);
      const apiNote = apiHasIt
        ? ' (graph API has the waypoint — UI did not render it)'
        : ` (graph API HTTP ${response.status()}, waypoint absent there too)`;
      throw new Error(
        `Expected waypoint "${workload}" visible in UI graph for cluster "${cluster}" (namespace=${namespace})${apiNote}`,
        { cause: e }
      );
    }
  }

  /** Assert traffic edges involve nodes from both clusters. */
  async expectTrafficFromClusters(cluster1: string, cluster2: string): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes, edges }) => {
      const trafficEdges = edges.filter(edge => edge.data?.[EdgeAttr.hasTraffic] === true);
      const nodeById = new Map(nodes.map(n => [n.id, n]));
      const clustersWithTraffic = new Set<string>();

      for (const edge of trafficEdges) {
        const srcId = edge.data?.source as string | undefined;
        const dstId = edge.data?.target as string | undefined;
        const srcCluster = srcId ? (nodeById.get(srcId)?.data?.[NodeAttr.cluster] as string | undefined) : undefined;
        const dstCluster = dstId ? (nodeById.get(dstId)?.data?.[NodeAttr.cluster] as string | undefined) : undefined;
        if (srcCluster) {
          clustersWithTraffic.add(srcCluster);
        }
        if (dstCluster) {
          clustersWithTraffic.add(dstCluster);
        }
      }

      expect(Array.from(clustersWithTraffic)).toContain(cluster1);
      expect(Array.from(clustersWithTraffic)).toContain(cluster2);
    });
  }

  async expectTrafficProtocol(protocol: string, visible: boolean): Promise<void> {
    await expectGraphTopology(this.page, ({ edges }) => {
      const edgeElems = edges.map(e => ({ data: e.data }));
      const count = select(edgeElems, { prop: 'protocol', op: '=', val: protocol }).length;
      if (visible) {
        expect(count).toBeGreaterThan(0);
      } else {
        expect(count).toBe(0);
      }
    });
  }

  async clickGraphTour(): Promise<void> {
    await this.page.locator('button#graph-tour').click();
  }

  async closeGraphTour(): Promise<void> {
    await this.page.locator('div[role="dialog"]').getByRole('button', { name: 'Close' }).click();
  }

  async expectGraphTourVisible(): Promise<void> {
    await expect(this.page.locator('.pf-v6-c-popover').getByText('Shortcuts')).toBeAttached();
  }

  async expectGraphTourHidden(): Promise<void> {
    await expect(this.page.locator('.pf-v6-c-popover')).toHaveCount(0);
  }

  async clickDurationMenu(): Promise<void> {
    await this.page.locator('button#time_range_duration-toggle').click();
  }

  async expectDurationMenuVisible(): Promise<void> {
    await expect(this.page.locator('button#time_range_duration-toggle')).toHaveAttribute('aria-expanded', 'true');
  }

  async expectDurationMenuHidden(): Promise<void> {
    await expect(this.page.locator('button#time_range_duration-toggle')).toHaveAttribute('aria-expanded', 'false');
  }

  async selectGraphDuration(duration: string): Promise<void> {
    await this.page.locator('button#time_range_duration-toggle').click();
    await this.page.locator(`button[id="${duration}"]`).click();
    await expect(this.page.locator('#loading_kiali_spinner')).toHaveCount(0);
  }

  async expectSelectedDuration(label: string): Promise<void> {
    await expect(this.page.locator('button#time_range_duration-toggle')).toContainText(label);
  }

  async clickRefreshMenu(): Promise<void> {
    await this.page.locator('button#time_range_refresh-toggle').click();
  }

  async expectRefreshMenuVisible(): Promise<void> {
    await expect(this.page.locator('button#time_range_refresh-toggle')).toHaveAttribute('aria-expanded', 'true');
  }

  async expectRefreshMenuHidden(): Promise<void> {
    await expect(this.page.locator('button#time_range_refresh-toggle')).toHaveAttribute('aria-expanded', 'false');
  }

  async selectGraphRefresh(refresh: string): Promise<void> {
    await this.page.locator('button#time_range_refresh-toggle').click();
    await this.page.locator(`button[id="${refresh}"]`).click();
    await expect(this.page.locator('#loading_kiali_spinner')).toHaveCount(0);
  }

  async expectSelectedRefresh(label: string): Promise<void> {
    await expect(this.page.locator('button#time_range_refresh-toggle')).toContainText(label);
  }

  async expectGraphType(graphType: string): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const nodeElems = nodes.map(n => ({ data: n.data }));
      if (graphType === 'app') {
        expect(select(nodeElems, { prop: NodeAttr.isBox, op: '=', val: 'app' }).length).toBeGreaterThan(0);
      } else if (graphType === 'service') {
        expect(select(nodeElems, { prop: NodeAttr.nodeType, op: '=', val: 'service' }).length).toBeGreaterThan(0);
      } else if (graphType === 'versionedApp') {
        expect(select(nodeElems, { prop: NodeAttr.nodeType, op: '=', val: 'app' }).length).toBeGreaterThan(0);
      } else if (graphType === 'workload') {
        expect(select(nodeElems, { prop: NodeAttr.nodeType, op: '=', val: 'workload' }).length).toBeGreaterThan(0);
      }
    });
  }

  async expectNamespaceDropdownSorted(): Promise<void> {
    await this.page.getByTestId('namespace-dropdown').click();
    const checkboxes = this.page.getByTestId('namespace-dropdown-list').locator('input[type="checkbox"][value]');
    await expect(checkboxes.first()).toBeVisible();
    const count = await checkboxes.count();
    expect(count).toBeGreaterThan(1);
    const namespaces: string[] = [];
    for (let i = 0; i < count; i++) {
      const value = await checkboxes.nth(i).getAttribute('value');
      if (value) {
        namespaces.push(value);
      }
    }
    const sorted = [...namespaces].sort((a, b) => a.localeCompare(b));
    expect(namespaces).toEqual(sorted);
    await this.page.getByTestId('namespace-dropdown').click();
  }

  async openContextMenuForService(serviceName: string, cluster?: string): Promise<void> {
    let nodeId = '';
    await expectGraphTopology(this.page, ({ nodes }) => {
      const node = nodes.find(
        n =>
          n.data.nodeType === 'service' &&
          n.data.service === serviceName &&
          (cluster === undefined || n.data.cluster === cluster)
      );
      expect(node).toBeTruthy();
      nodeId = node!.id;
    });
    await this.page.locator(`[data-id="${nodeId}"]`).click({ button: 'right' });
    await expect(this.page.locator('.pf-topology-context-menu__c-dropdown__menu')).toBeVisible();
  }

  async clickContextMenuItem(menuKey: string): Promise<void> {
    await this.page.locator('.pf-topology-context-menu__c-dropdown__menu').locator(`[data-test="${menuKey}"]`).click();
  }

  async expectWizardVisible(wizardKey: string): Promise<void> {
    await expect(this.page.locator(`[data-test="${wizardKey}_modal"]`)).toBeAttached();
  }

  async clickContextMenuLink(linkText: string): Promise<void> {
    const menu = this.page.locator('.pf-topology-context-menu__c-dropdown__menu');
    const item = menu.locator('button').filter({ hasText: linkText });
    await expect(item.first()).toBeVisible();
    await item.first().click();
  }

  async confirmDeleteTrafficRouting(): Promise<void> {
    await this.page.getByRole('button', { name: /delete/i }).click();
    await waitForLoadingComplete(this.page);
  }

  async expectBookinfoAcrossEastWest(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const boxes = nodes.filter(n => n.data.isBox === 'namespace' && n.data.namespace === 'bookinfo');
      expect(boxes.filter(n => n.data.cluster === 'east').length).toBe(1);
      expect(boxes.filter(n => n.data.cluster === 'west').length).toBe(1);
    });
  }

  async expectSummaryWorkloadDetailsLink(cluster: string): Promise<void> {
    const panel = this.page.locator('#target-panel-node, #graph-side-panel, [id^="target-panel"]').first();
    await expect(
      panel.locator(`a[href*="clusterName=${cluster}"], button[data-href*="clusterName=${cluster}"]`).first()
    ).toBeVisible();
  }

  async expectTracesTabClusterParam(cluster: string): Promise<void> {
    await this.page.getByRole('tab', { name: 'Traces' }).click();
    await waitForLoadingComplete(this.page);
    await expect(
      this.page.locator(`a[href*="clusterName=${cluster}"], button[data-href*="clusterName=${cluster}"]`).first()
    ).toBeVisible();
  }

  async expectContextMenuItemDisabledInViewOnly(menuKey: string): Promise<void> {
    const menu = this.page.locator('.pf-topology-context-menu__c-dropdown__menu');
    const item = menu.locator(`[data-test="${menuKey}"]`);
    await expect(item).toHaveClass(/pf-m-disabled/);
    await expect(item.locator('button')).toBeDisabled();
    // Tooltip wraps the immediate parent div; disabled button has pointer-events: none.
    await this.expectViewOnlyTooltip(menu.locator(`div:has(> [data-test="${menuKey}"])`));
  }

  async expectContextMenuItemEnabledInViewOnly(menuKey: string): Promise<void> {
    const item = this.page.locator('.pf-topology-context-menu__c-dropdown__menu').locator(`[data-test="${menuKey}"]`);
    await expect(item).not.toHaveClass(/pf-m-disabled/);
    await expect(item.locator('button')).toBeEnabled();
  }

  async expectDeleteTrafficRoutingModal(): Promise<void> {
    await expect(this.page.locator('[data-test="delete-traffic-routing-modal"]')).toBeAttached();
  }

  async clickGraphNode(name: string, nodeType: string, cluster?: string): Promise<void> {
    const prop = nodeType === 'service' ? NodeAttr.service : nodeType === 'workload' ? 'workload' : NodeAttr.app;
    let nodeId = '';
    await expectGraphTopology(this.page, ({ nodes }) => {
      const node = nodes.find(
        n =>
          n.data.nodeType === (nodeType === 'workload' ? 'app' : nodeType) &&
          n.data[prop] === name &&
          (cluster === undefined || n.data.cluster === cluster) &&
          (nodeType !== 'workload' || n.data.isBox === undefined)
      );
      expect(node).toBeTruthy();
      nodeId = node!.id;
    });
    await this.page.locator(`[data-id="${nodeId}"]`).click();
  }

  async openSidePanelKebab(): Promise<void> {
    await this.page.locator('#summary-node-kebab').click();
  }

  async clickSidePanelKebabItem(menuKey: string): Promise<void> {
    await this.page.locator(`#summary-node-actions [data-test="${menuKey}"]`).click();
  }

  async expectSidePanelKebabItemDisabledInViewOnly(menuKey: string): Promise<void> {
    const actions = this.page.locator('#summary-node-actions');
    const item = actions.locator(`[data-test="${menuKey}"]`);
    await expect(item).toHaveClass(/pf-m-disabled/);
    await expect(item.locator('button')).toBeDisabled();
    await this.expectViewOnlyTooltip(actions.locator(`div:has(> [data-test="${menuKey}"])`));
  }

  /** PF Tooltip only listens on the wrapper around a disabled DropdownItem. */
  private async expectViewOnlyTooltip(tooltipTrigger: Locator): Promise<void> {
    await tooltipTrigger.hover({ force: true });
    await tooltipTrigger.dispatchEvent('mouseenter');
    // Other PF tooltips (e.g. the graph layout selector) can linger visible in the
    // DOM, and successive hovers of these items leave escaped view-only tooltips
    // behind — both make an unscoped getByRole('tooltip') hit strict-mode violations.
    await expect(this.page.getByRole('tooltip').filter({ hasText: VIEW_ONLY_TOOLTIP }).first()).toBeVisible();
  }

  async expectSidePanelKebabItemEnabledInViewOnly(menuKey: string): Promise<void> {
    const item = this.page.locator(`#summary-node-actions [data-test="${menuKey}"]`);
    await expect(item).not.toHaveClass(/pf-m-disabled/);
    await expect(item.locator('button')).toBeEnabled();
  }

  async expectSidePanelClusterBadgeHidden(): Promise<void> {
    await expect(this.page.locator('#graph-side-panel #pfbadge-C')).toHaveCount(0);
  }

  async expectSidePanelClusterBadgeVisible(cluster: string): Promise<void> {
    const panel = this.page.locator('#graph-side-panel');
    await expect(panel.locator('#pfbadge-C')).toBeVisible();
    await expect(panel).toContainText(cluster);
  }

  async expectSidePanelLinksContain(param: string): Promise<void> {
    const panel = this.page.locator('#graph-side-panel');
    await expect(panel.locator(linkSelector(param)).first()).toBeVisible();
  }

  async pressReplay(): Promise<void> {
    await this.getBySel('graph-replay-button').click();
  }

  async expectReplayCloseVisible(): Promise<void> {
    await expect(this.getBySel('graph-replay-close-button')).toBeVisible();
  }

  async pressReplayPlay(): Promise<void> {
    await this.getBySel('graph-replay-play-button').click();
  }

  async expectReplaySliderVisible(): Promise<void> {
    await expect(this.page.locator('#replay-slider')).toBeVisible();
  }

  async pressReplaySpeed(speed: string): Promise<void> {
    await this.getBySel(`speed-${speed}`).click();
  }

  async pressReplayPause(): Promise<void> {
    await this.getBySel('graph-replay-pause-button').click();
  }

  async pressReplayClose(): Promise<void> {
    await this.getBySel('graph-replay-close-button').click();
  }

  async expectReplaySliderHidden(): Promise<void> {
    await expect(this.page.locator('#replay-slider')).toHaveCount(0);
  }

  async fillFind(expression: string): Promise<void> {
    await this.page.locator('#graph_find').fill(expression);
    await this.page.locator('#graph_find').press('Enter');
    await expect(this.page.locator('#graph_find')).toHaveValue(expression.replace('{enter}', ''));
  }

  async fillHide(expression: string): Promise<void> {
    await this.page.locator('#graph_hide').fill(expression);
    await this.page.locator('#graph_hide').press('Enter');
  }

  async clearFindHide(): Promise<void> {
    await this.page.locator('#graph_hide').clear();
    await this.page.locator('#graph_find').clear();
  }

  async expectNoHighlightedNodes(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const highlighted = nodes.filter(n => n.data.isFind);
      expect(highlighted.length).toBe(0);
    });
  }

  async expectUnhealthyWorkloadsHighlighted(): Promise<void> {
    const expected = [
      { app: 'w-server', version: 'v1', namespace: 'alpha' },
      { app: 'w-server', version: undefined, namespace: 'alpha' },
      { app: 'y-server', version: 'v1', namespace: 'alpha' },
      { app: 'y-server', version: undefined, namespace: 'alpha' }
    ];
    await expectGraphTopology(this.page, ({ nodes }) => {
      const unhealthy = nodes
        .filter(n => n.data.isFind)
        .map(n => ({
          app: n.data.app,
          version: n.data.version,
          namespace: n.data.namespace
        }));
      for (const item of expected) {
        expect(unhealthy).toEqual(expect.arrayContaining([expect.objectContaining(item)]));
      }
    });
  }

  async expectNoUnhealthyVisibleWorkloads(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const visible = nodes.filter(n => n.visible);
      const ok = visible.every(n => n.data.healthStatus !== 'Failure' || n.data.nodeType === 'box');
      expect(ok).toBe(true);
    });
  }

  async openFindPresets(): Promise<void> {
    await this.getBySel('find-options-dropdown').click();
    await expect(this.page.locator('#graph-find-presets')).toContainText('Find: unhealthy nodes');
  }

  async selectFindPreset(option: string): Promise<void> {
    await this.page.locator('#graph-find-presets').getByText(option).click();
    await expect(this.page.locator('#graph_find')).not.toHaveValue('');
  }

  async openHidePresets(): Promise<void> {
    await this.getBySel('hide-options-dropdown').click();
    await expect(this.page.locator('#graph-hide-presets')).toContainText('Hide: healthy nodes');
  }

  async selectHidePreset(option: string): Promise<void> {
    await this.page.locator('#graph-hide-presets').getByText(option).click();
    await expect(this.page.locator('#graph_hide')).not.toHaveValue('');
  }

  async expectNoHealthyVisibleWorkloads(): Promise<void> {
    await expectGraphTopology(this.page, ({ nodes }) => {
      const visible = nodes.filter(n => n.visible);
      const ok = visible.every(n => n.data.healthStatus !== 'Healthy' || n.data.nodeType === 'box');
      expect(ok).toBe(true);
    });
  }

  async openFindHideHelp(): Promise<void> {
    await this.page.getByTestId('graph-find-hide-help-button').click();
    await expect(this.page.getByTestId('graph-find-hide-help')).toBeVisible();
  }

  async expectFindHideHelpSections(...sections: string[]): Promise<void> {
    const tabs = this.page.locator('#graph_find_help_tabs');
    for (const section of sections) {
      await expect(tabs.getByRole('tab', { name: section })).toBeVisible();
    }
  }

  async expectFindError(message: string): Promise<void> {
    await expect(this.page.getByText(message)).toBeVisible();
  }

  async collapseSidePanelIfExpanded(): Promise<void> {
    const hideToggle = this.page.locator('#graph-side-panel').getByText('Hide', { exact: true });
    if (await hideToggle.isVisible()) {
      await hideToggle.click();
    }
  }

  async clickToolbarButton(id: string): Promise<void> {
    await this.collapseSidePanelIfExpanded();
    const button = this.toolbarButton(id);
    await expect(button).toBeVisible();
    await button.click();
  }

  async expectToolbarButtonEnabled(id: string): Promise<void> {
    const button = this.toolbarButton(id);
    await expect(button).toBeVisible();
    await expect(button).toBeEnabled();
  }

  async expectToolbarButtonActive(id: string, active: boolean): Promise<void> {
    const button = this.toolbarButton(id);
    await expect(button).toBeVisible();
    const icon = button.locator('.pf-v6-c-icon__content');
    if (active) {
      await expect(icon).toHaveClass(/pf-m-custom/);
    } else {
      await expect(icon).not.toHaveClass(/pf-m-custom/);
    }
  }

  async prepareToolbarButton(id: string, active: boolean): Promise<void> {
    const button = this.toolbarButton(id);
    await expect(button).toBeVisible();
    const icon = button.locator('.pf-v6-c-icon__content');
    const className = await icon.getAttribute('class');
    const isActive = className?.includes('pf-m-custom') ?? false;
    if (isActive !== active) {
      await this.clickToolbarButton(id);
    }
  }

  async expectLegendVisible(): Promise<void> {
    await expect(this.page.locator('[data-test="graph-legend"]')).toBeVisible();
  }

  async expectLegendHidden(): Promise<void> {
    await expect(this.page.locator('[data-test="graph-legend"]')).toHaveCount(0);
  }

  async closeLegendWithCross(): Promise<void> {
    await this.page.locator('#legend_close').click();
  }

  async expectReadOnlyWizardYaml(wizardKey: string): Promise<void> {
    const title = `View ${WIZARD_TITLES[wizardKey]}`;
    const dialog = this.page.getByRole('dialog');
    await expect(dialog.getByRole('heading', { name: title })).toBeVisible();
    await expect(dialog.getByRole('button', { name: 'Copy' })).toBeVisible();
    await expect(dialog.getByRole('button', { name: 'Download' })).toBeVisible();
    await expect(dialog.getByRole('code').first()).toBeAttached();
    await expect(dialog.getByRole('contentinfo').getByRole('button', { name: 'Close' })).toBeVisible();
  }

  async clickGraphEdge(fromName: string, fromType: string, toName: string, toType: string): Promise<void> {
    const fromProp = fromType === 'app' ? 'app' : 'service';
    const toProp = toType === 'app' ? 'app' : 'service';
    let edgeId = '';
    await expectGraphTopology(this.page, ({ nodes, edges }) => {
      const fromNode = nodes.find(n => n.data.nodeType === fromType && n.data[fromProp] === fromName);
      const toNode = nodes.find(n => n.data.nodeType === toType && n.data[toProp] === toName);
      expect(fromNode).toBeTruthy();
      expect(toNode).toBeTruthy();
      const edge = edges.find(e => e.data.source === fromNode!.id && e.data.target === toNode!.id);
      expect(edge).toBeTruthy();
      edgeId = edge!.id;
    });
    await this.page.locator(`[data-id="${edgeId}"]`).click();
  }

  async expectSummaryPanelContains(text: string): Promise<void> {
    await expect(this.page.locator('#graph-side-panel')).toContainText(text);
  }

  async expectGraphCacheEnabled(): Promise<void> {
    const response = await this.page.request.get(kialiUrl('/api/test/metrics/graph/cache'));
    expect(response.ok()).toBeTruthy();
  }

  async readGraphCacheMetrics(): Promise<GraphCacheMetrics> {
    const response = await this.page.request.get(kialiUrl('/api/test/metrics/graph/cache'));
    expect(response.ok()).toBeTruthy();
    return (await response.json()) as GraphCacheMetrics;
  }

  async openGraphWithRefresh(namespace: string, refreshMs: number): Promise<void> {
    const graphResponse = this.page.waitForResponse(
      response => response.url().includes('/api/namespaces/graph') && response.request().method() === 'GET'
    );
    await gotoConsolePage(
      this.page,
      'graph/namespaces',
      {
        duration: '60s',
        edges: 'noEdgeLabels',
        graphType: 'app',
        namespaces: namespace,
        refresh: String(refreshMs)
      },
      { waitForLoad: false }
    );
    const url = this.page.url();
    if (!url.includes('/ossmconsole/')) {
      await graphResponse;
    }
    await waitForLoadingComplete(this.page);
  }

  async refreshGraphTimes(times: number): Promise<void> {
    for (let i = 0; i < times; i++) {
      const graphResponse = this.page
        .waitForResponse(
          response => response.url().includes('/api/namespaces/graph') && response.request().method() === 'GET',
          { timeout: 60_000 }
        )
        .catch(() => undefined);
      await this.getBySel('refresh-button').first().click();
      const url = this.page.url();
      if (!url.includes('/ossmconsole/')) {
        await graphResponse;
      }
      await waitForLoadingComplete(this.page);
      // PF refresh button debounce: the UI rate-limits graph re-fetches, so a short
      // settle delay after the API response is still required for deterministic rendering.
      await this.page.waitForTimeout(600);
    }
  }

  async expectGraphCacheMetricsIncreased(before: GraphCacheMetrics, minMisses: number, minHits: number): Promise<void> {
    const after = await this.readGraphCacheMetrics();
    expect(after.graphCacheMisses).toBeGreaterThanOrEqual(before.graphCacheMisses + minMisses);
    expect(after.graphCacheHits).toBeGreaterThanOrEqual(before.graphCacheHits + minHits);
  }
}
