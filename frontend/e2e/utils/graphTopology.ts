import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';

import { ensureReactFiberHelpers } from './reactFiber';
import { clickRefreshAndWait } from './transition';

export type TopologyNode = {
  data: Record<string, unknown>;
  id: string;
  visible: boolean;
};

export type TopologyEdge = {
  data: Record<string, unknown>;
  id: string;
};

export type GraphTopology = {
  edges: TopologyEdge[];
  graphType?: string;
  nodes: TopologyNode[];
};

type MiniGraphNodeData = {
  app?: string;
  cluster?: string;
  isBox?: string;
  namespace?: string;
  nodeType?: string;
  service?: string;
  workload?: string;
};

export const nodeInfo = (nodeType: string, graphType: string): { isBox?: string; nodeType: string } => {
  let isBox: string | undefined;
  if (nodeType === 'app') {
    nodeType = 'box';
    isBox = 'app';
  } else if (nodeType === 'workload' && graphType === 'versionedApp') {
    nodeType = 'app';
  }

  return {
    isBox,
    nodeType
  };
};

export const findMiniGraphNode = (
  topology: GraphTopology,
  name: string,
  type: string,
  cluster: string,
  namespace = 'bookinfo'
): TopologyNode | undefined => {
  const graphType = topology.graphType ?? 'versionedApp';
  const { isBox, nodeType } = nodeInfo(type, graphType);
  return topology.nodes.find(n => {
    const data = n.data as MiniGraphNodeData;
    if (
      data.cluster !== cluster ||
      data.namespace !== namespace ||
      data.nodeType !== nodeType ||
      data.isBox !== isBox
    ) {
      return false;
    }
    if (type === 'app') {
      return data.app === name;
    }
    if (type === 'service') {
      return data.service === name;
    }
    if (type === 'workload') {
      return data.workload === name;
    }
    return false;
  });
};

type ComponentGraphState = Record<string, unknown>;

type GraphControllerOperation = { type: 'read' } | { type: 'scale'; factor: number; times: number };

/**
 * Read or mutate PF topology graph via React fiber.
 * TODO(#9712): Prefer DOM/data-test assertions when graph exposes stable test hooks.
 */
async function evaluateGraphPageComponent(
  page: Page,
  componentName: string,
  stateFilter: ComponentGraphState,
  operation: GraphControllerOperation
): Promise<GraphTopology | void> {
  await ensureReactFiberHelpers(page);
  return page.evaluate(
    ({ componentName: name, stateFilter: filter, operation: op }) => {
      if (!window.__kialiFiber) {
        throw new Error('React fiber helpers not installed');
      }
      const component = window.__kialiFiber.findComponentTree(name, { state: filter });
      const state = component.state as {
        graphRefs: {
          getController: () => {
            getElements: () => Array<{
              getData: () => Record<string, unknown>;
              getId: () => string;
              getKind: () => string;
              isVisible?: () => boolean;
            }>;
            hasGraph: () => boolean;
          };
        };
      };
      const controller = state.graphRefs.getController();
      if (!controller.hasGraph()) {
        throw new Error('Graph controller has no graph');
      }
      if (op.type === 'scale') {
        const graph = controller.getGraph();
        for (let i = 0; i < op.times; i++) {
          graph.scaleBy(op.factor);
        }
        return;
      }
      const elems = controller.getElements();
      const nodes: TopologyNode[] = [];
      const edges: TopologyEdge[] = [];
      const modelNode = 'node';
      const modelGroup = 'group';
      const modelEdge = 'edge';
      elems.forEach(el => {
        const kind = el.getKind?.();
        if (kind === modelNode || kind === modelGroup) {
          nodes.push({
            id: el.getId(),
            data: el.getData(),
            visible: el.isVisible?.() ?? true
          });
        } else if (kind === modelEdge) {
          edges.push({ id: el.getId(), data: el.getData() });
        }
      });
      const dataSource = component.props.dataSource as { fetchParameters?: { graphType?: string } } | undefined;
      return { edges, graphType: dataSource?.fetchParameters?.graphType, nodes };
    },
    { componentName, stateFilter, operation }
  );
}

async function readComponentGraphTopology(
  page: Page,
  componentName: string,
  stateFilter: ComponentGraphState
): Promise<GraphTopology> {
  return (await evaluateGraphPageComponent(page, componentName, stateFilter, { type: 'read' })) as GraphTopology;
}

/** Nodes in `cluster` (non-box) must be marked inaccessible for limited-user RBAC graphs. */
export async function expectGraphNodesRestrictedInCluster(page: Page, cluster: string): Promise<void> {
  await expectGraphTopology(page, ({ nodes }) => {
    const filtered = nodes.filter(n => n.data.cluster === cluster && !n.data.isBox);
    expect(filtered.length, `Expected graph nodes in cluster ${cluster}`).toBeGreaterThan(0);
    for (const node of filtered) {
      expect(node.data.isInaccessible, `node ${node.id} in ${cluster}`).toBeTruthy();
    }
  });
}

/** Minigraph nodes in `cluster` must be inaccessible for limited-user RBAC. */
export async function expectMiniGraphNodesRestrictedInCluster(page: Page, cluster: string): Promise<void> {
  await expect(async () => {
    const topology = await readMiniGraphTopology(page);
    const filtered = topology.nodes.filter(n => n.data.cluster === cluster && !n.data.isBox);
    expect(filtered.length, `Expected minigraph nodes in cluster ${cluster}`).toBeGreaterThan(0);
    for (const node of filtered) {
      expect(node.data.isInaccessible, `minigraph node ${node.id} in ${cluster}`).toBeTruthy();
    }
  }).toPass({ intervals: [2_000, 3_000], timeout: 60_000 });
}

export async function readGraphTopology(page: Page): Promise<GraphTopology> {
  return readComponentGraphTopology(page, 'GraphPageComponent', {
    graphData: { isLoading: false },
    isReady: true
  });
}

export async function scaleGraphBy(page: Page, factor = 4 / 3, times = 6): Promise<void> {
  await evaluateGraphPageComponent(
    page,
    'GraphPageComponent',
    {
      graphData: { isLoading: false },
      isReady: true
    },
    { type: 'scale', factor, times }
  );
}

export async function readMiniGraphTopology(page: Page): Promise<GraphTopology> {
  return readComponentGraphTopology(page, 'MiniGraphCardComponent', {
    isLoading: false,
    isReady: true
  });
}

export async function expectMiniGraphReady(page: Page): Promise<void> {
  const miniGraph = page.locator('#MiniGraphCard');
  await expect(miniGraph).toBeVisible();

  await expect(async () => {
    const ready = page.locator('#MiniGraphCard[data-ready="true"]');
    if (!(await ready.isVisible())) {
      await clickRefreshAndWait(page);
      throw new Error('minigraph not ready yet');
    }
    const topology = await readMiniGraphTopology(page);
    if (topology.nodes.length === 0) {
      await clickRefreshAndWait(page);
      throw new Error('minigraph has no nodes yet');
    }
  }).toPass({ intervals: [3_000], timeout: 120_000 });
}

export async function expectGraphTopology(page: Page, assertFn: (topology: GraphTopology) => void): Promise<void> {
  let lastError: unknown;
  await expect
    .poll(
      async () => {
        try {
          const topology = await readGraphTopology(page);
          assertFn(topology);
          // Clear it: a failure on an earlier poll must not fail a run that later passes.
          lastError = undefined;
          return true;
        } catch (error) {
          lastError = error;
          await clickRefreshAndWait(page);
          return false;
        }
      },
      { intervals: [3_000], timeout: 120_000 }
    )
    .toBe(true);
  if (lastError) {
    throw lastError;
  }
}
