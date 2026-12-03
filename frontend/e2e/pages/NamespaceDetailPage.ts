import { expect } from '@playwright/test';
import { BasePage } from './BasePage';
import { gotoConsolePage } from '../utils/navigation';
import { expectMiniGraphReady } from '../utils/graphTopology';
import { linkSelector } from '../utils/linkSelector';
import { waitForLoadingComplete } from '../utils/transition';
import { kialiUrl } from '../utils/kialiUrl';
import { isOssmc } from '../utils/kialiConfig';

export class NamespaceDetailPage extends BasePage {
  private targetNamespace = '';

  async open(namespace: string, query: Record<string, string> = {}): Promise<void> {
    this.targetNamespace = namespace;
    if (isOssmc()) {
      await this.page.route('**/api/namespaces/graph*', route => route.continue());
    }
    await gotoConsolePage(this.page, `namespaces/${namespace}`, query);
    if (isOssmc()) {
      await this.page.waitForResponse(response => response.url().includes('/api/namespaces/graph'));
    }
    await waitForLoadingComplete(this.page);
  }

  async expectOverview(namespace: string): Promise<void> {
    await expect(this.getBySel(`namespace-detail-overview-${namespace}`)).toBeVisible();
  }

  async expectTitle(name: string): Promise<void> {
    if (isOssmc()) {
      await expect(this.page.getByText(name, { exact: true })).toBeVisible();
    } else {
      await expect(this.getBySel('namespace-detail-title-row')).toContainText(name);
    }
  }

  async expectDetailsCardEntry(term: string): Promise<void> {
    await expect(this.getBySel('namespace-details-card')).toContainText(term);
  }

  async expectCard(title: 'Annotations' | 'Labels' | 'Resources'): Promise<void> {
    const testId =
      title === 'Resources'
        ? 'namespace-resources-card'
        : title === 'Labels'
          ? 'namespace-labels-card'
          : 'namespace-annotations-card';
    await expect(this.getBySel(testId)).toBeVisible();
  }

  async expectResourceLink(resource: string): Promise<void> {
    await expect(
      this.getBySel('namespace-resources-card').locator(linkSelector()).filter({ hasText: resource }).first()
    ).toBeVisible();
  }

  async expectMinigraphVisible(): Promise<void> {
    await expect(this.page.locator('#MiniGraphCard')).toBeVisible();
    await expectMiniGraphReady(this.page);
  }

  async openActionsMenu(): Promise<void> {
    await waitForLoadingComplete(this.page);
    await expect(this.page.locator('[role="dialog"]')).toHaveCount(0);
    if (isOssmc()) {
      await this.page.locator('button#minigraph-toggle').click();
    } else {
      await this.getBySel('namespace-actions-toggle').click();
    }
    await expect(this.page.locator('[role="menu"]')).toBeVisible();
  }

  async hasSidecarInjectionAction(action: 'disable' | 'enable' | 'remove'): Promise<boolean> {
    const selector = `${action}-${this.targetNamespace}-namespace-sidecar-injection`;
    // PF only renders dropdown menu items after the menu is opened, so the
    // count is always zero while it is closed.
    await this.openActionsMenu();
    const available = (await this.getBySel(selector).count()) > 0;
    await this.page.locator('body').click({ position: { x: 0, y: 0 } });
    await expect(this.page.locator('[role="menu"]')).toHaveCount(0);
    return available;
  }

  private async clickSidecarInjectionAction(action: 'disable' | 'enable' | 'remove'): Promise<void> {
    await this.openActionsMenu();
    const selector = `${action}-${this.targetNamespace}-namespace-sidecar-injection`;
    const menuItem = this.getBySel(selector);
    if ((await menuItem.count()) === 0) {
      throw new Error(
        `Sidecar injection action "${action}" is not available for namespace ${this.targetNamespace}. ` +
          'Ensure istioInjectionAction is enabled and the cluster is not in istio upgrade mode.'
      );
    }
    await menuItem.click();
    await this.confirmTrafficPolicyModal();
  }

  async confirmTrafficPolicyModal(): Promise<void> {
    const patchPromise = this.page.waitForResponse(
      response => response.request().method() === 'PATCH' && response.url().includes('/api/namespaces/')
    );
    const confirm = this.getBySel('confirm-create');
    await expect(confirm).toBeVisible();
    await expect(confirm).toBeEnabled();
    await confirm.click();
    await patchPromise;
    await expect(this.page.locator('[role="dialog"]')).toHaveCount(0);
    await waitForLoadingComplete(this.page);
  }

  async enableNamespaceInjection(): Promise<void> {
    await this.clickSidecarInjectionAction('enable');
  }

  async disableNamespaceInjection(): Promise<void> {
    await this.clickSidecarInjectionAction('disable');
  }

  async removeNamespaceInjection(): Promise<void> {
    await this.clickSidecarInjectionAction('remove');
  }

  async applyTrafficPolicyAction(action: 'create' | 'delete' | 'update'): Promise<void> {
    await this.openActionsMenu();
    const label = `${action[0].toUpperCase()}${action.slice(1)} Traffic Policies`;
    await this.page.getByRole('menuitem', { name: label }).click();
    await waitForLoadingComplete(this.page);
    if (action === 'create' || action === 'update') {
      await this.getBySel(action).click();
    }
    await this.getBySel('confirm-create').click();
    await waitForLoadingComplete(this.page);
  }

  async expectInfoMessage(message: string): Promise<void> {
    await expect(this.page.getByText(message)).toBeVisible();
  }

  async expectNamespaceInjectionLabel(state: 'absent' | 'disabled' | 'enabled'): Promise<void> {
    const response = await this.page.request.get(kialiUrl(`/api/namespaces/${this.targetNamespace}/info`));
    expect(response.ok()).toBeTruthy();
    const body = await response.json();
    if (state === 'enabled') {
      expect(body.labels['istio-injection']).toBe('enabled');
    } else if (state === 'disabled') {
      expect(body.labels['istio-injection']).toBe('disabled');
    } else {
      expect(body.labels).not.toHaveProperty('istio-injection');
    }
  }

  async expectActionAbsent(optionLabel: string): Promise<void> {
    await this.openActionsMenu();
    await expect(this.page.locator('[role="menu"]')).toBeVisible();
    await expect(this.page.locator('[role="menu"]').getByText(optionLabel, { exact: true })).toHaveCount(0);
    await this.page.locator('body').click({ position: { x: 0, y: 0 } });
    await expect(this.page.locator('[role="menu"]')).toHaveCount(0);
  }

  async clickAmbientAction(action: 'add' | 'remove'): Promise<void> {
    await this.openActionsMenu();
    const selector = `${action}-${this.targetNamespace}-namespace-ambient`;
    await this.getBySel(selector).click();
    await this.confirmTrafficPolicyModal();
  }

  async expectNamespaceLabel(labelKey: string, labelValue?: string): Promise<void> {
    const response = await this.page.request.get(kialiUrl(`/api/namespaces/${this.targetNamespace}/info`));
    expect(response.ok()).toBeTruthy();
    const body = await response.json();
    if (labelValue === undefined) {
      expect(body.labels).not.toHaveProperty(labelKey);
    } else {
      expect(body.labels[labelKey]).toBe(labelValue);
    }
  }
}
