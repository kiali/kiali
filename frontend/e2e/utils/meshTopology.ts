import { expect, type Page } from '@playwright/test';

import { ensureReactFiberHelpers } from './reactFiber';

/**
 * Select a mesh topology node by label via MeshPageComponent React state.
 * TODO(#9712): Prefer DOM/data-test assertions when the mesh page exposes stable test hooks.
 */
export async function selectMeshNodeByLabel(
  page: Page,
  label: string,
  cluster?: string,
  nodeType?: string
): Promise<void> {
  // The mesh graph may still be loading, and in OSSMC the console's React tree
  // takes a few seconds to mount after the page load event, so the fiber walk
  // can transiently find no root. Retry, like expectGraphTopology does.
  const select = async (): Promise<void> => {
    await ensureReactFiberHelpers(page);
    await page.evaluate(
      ({ label: nodeLabel, cluster: clusterName, nodeType: expectedNodeType }) => {
        if (!window.__kialiFiber) {
          throw new Error('React fiber helpers not installed');
        }
        const component = window.__kialiFiber.findComponentTree('MeshPageComponent', { state: { isReady: true } });

        const state = component.state as {
          meshRefs: {
            getController: () => {
              getElements: () => Array<{
                getData: () => Record<string, unknown>;
                getId: () => string;
                getKind: () => string;
                getLabel: () => string;
              }>;
              hasGraph: () => boolean;
            };
            setSelectedIds: (values: string[]) => void;
          };
        };

        const controller = state.meshRefs.getController();
        if (!controller.hasGraph()) {
          throw new Error('Mesh controller has no graph');
        }

        const elements = controller.getElements();
        const nodeKind = 'node';
        const nodes = elements.filter(el => el.getKind?.() === nodeKind);
        const node = nodes.find(n => {
          const labelMatches = n.getLabel().toLowerCase() === nodeLabel.toLowerCase();
          if (!labelMatches) {
            return false;
          }
          const data = n.getData() as { cluster?: string; nodeType?: string };
          if (expectedNodeType && data.nodeType !== expectedNodeType) {
            return false;
          }
          if (clusterName && data.cluster !== clusterName) {
            return false;
          }
          return true;
        });
        if (!node) {
          const hints = [
            clusterName ? `cluster "${clusterName}"` : '',
            expectedNodeType ? `nodeType "${expectedNodeType}"` : ''
          ].filter(Boolean);
          const hint = hints.length ? ` (${hints.join(', ')})` : '';
          throw new Error(`Mesh node with label "${nodeLabel}"${hint} not found`);
        }

        state.meshRefs.setSelectedIds([node.getId()]);
      },
      { label, cluster, nodeType }
    );
  };
  await expect(select).toPass({ intervals: [2_000], timeout: 60_000 });
}

export async function selectClusterMeshNode(page: Page, cluster?: string): Promise<void> {
  await selectMeshNodeByInfraType(page, 'cluster', cluster);
}

export async function selectTracingMeshNode(page: Page): Promise<void> {
  try {
    await selectMeshNodeByLabel(page, 'Jaeger');
  } catch {
    await selectMeshNodeByLabel(page, 'Tempo');
  }
}

export async function selectAmbientIstiodMeshNode(page: Page): Promise<void> {
  await selectMeshNodeByInfraType(page, 'istiod', undefined, true);
}

export async function selectNonAmbientIstiodMeshNode(page: Page): Promise<void> {
  await selectMeshNodeByInfraType(page, 'istiod', undefined, false);
}

/**
 * Select a mesh topology node by infra type (e.g. tracing backend) via React state.
 * TODO(#9712): Prefer DOM/data-test assertions when the mesh page exposes stable test hooks.
 */
async function selectMeshNodeByInfraType(
  page: Page,
  infraType: string,
  cluster?: string,
  isAmbient?: boolean
): Promise<void> {
  // Same transient-loading retry as selectMeshNodeByLabel.
  const select = async (): Promise<void> => {
    await ensureReactFiberHelpers(page);
    await page.evaluate(
      ({ type, clusterName, ambient }) => {
        if (!window.__kialiFiber) {
          throw new Error('React fiber helpers not installed');
        }
        const component = window.__kialiFiber.findComponentTree('MeshPageComponent', { state: { isReady: true } });

        const state = component.state as {
          meshRefs: {
            getController: () => {
              getElements: () => Array<{
                getData: () => { cluster?: string; infraType?: string; isAmbient?: boolean };
                getId: () => string;
                getKind: () => string;
              }>;
              hasGraph: () => boolean;
            };
            setSelectedIds: (values: string[]) => void;
          };
        };

        const controller = state.meshRefs.getController();
        if (!controller.hasGraph()) {
          throw new Error('Mesh controller has no graph');
        }

        const elements = controller.getElements();
        const nodes = elements.filter(el => el.getKind?.() === 'node');
        const node = nodes.find(n => {
          const data = n.getData();
          if (data.infraType !== type) {
            return false;
          }
          if (clusterName && data.cluster !== clusterName) {
            return false;
          }
          if (ambient !== undefined && Boolean(data.isAmbient) !== ambient) {
            return false;
          }
          return true;
        });
        if (!node) {
          const hints = [
            clusterName ? `cluster="${clusterName}"` : '',
            ambient === undefined ? '' : `isAmbient=${ambient}`
          ].filter(Boolean);
          const hint = hints.length ? ` (${hints.join(', ')})` : '';
          throw new Error(`Mesh node with infraType "${type}"${hint} not found`);
        }

        state.meshRefs.setSelectedIds([node.getId()]);
      },
      { type: infraType, clusterName: cluster, ambient: isAmbient }
    );
  };
  await expect(select).toPass({ intervals: [2_000], timeout: 60_000 });
}
