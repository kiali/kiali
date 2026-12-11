import { test as base } from '@playwright/test';
import { AiChatbotPage } from '../pages/AiChatbotPage';
import { AppearancePage } from '../pages/AppearancePage';
import { AppDetailsPage } from '../pages/AppDetailsPage';
import { AppsPage } from '../pages/AppsPage';
import { GraphPage } from '../pages/GraphPage';
import { IstioConfigPage } from '../pages/IstioConfigPage';
import { IstioConfigWizardPage } from '../pages/IstioConfigWizardPage';
import { K8sRoutingWizardPage } from '../pages/K8sRoutingWizardPage';
import { MeshPage } from '../pages/MeshPage';
import { NamespaceDetailPage } from '../pages/NamespaceDetailPage';
import { NamespacesPage } from '../pages/NamespacesPage';
import { OverviewPage } from '../pages/OverviewPage';
import { ServiceDetailsPage } from '../pages/ServiceDetailsPage';
import { ServicesPage } from '../pages/ServicesPage';
import { SidebarPage } from '../pages/SidebarPage';
import { WorkloadDetailsPage } from '../pages/WorkloadDetailsPage';
import { WorkloadsPage } from '../pages/WorkloadsPage';
import { type DemoDeployment, type DemoDeploymentTarget, withScaledDownDemoDeployment } from '../utils/demoApps';

type KialiFixtures = {
  aiChatbotPage: AiChatbotPage;
  appearancePage: AppearancePage;
  appDetailsPage: AppDetailsPage;
  appsPage: AppsPage;
  demoToScaleDown: DemoDeploymentTarget | undefined;
  graphPage: GraphPage;
  istioConfigPage: IstioConfigPage;
  istioConfigWizardPage: IstioConfigWizardPage;
  k8sRoutingWizardPage: K8sRoutingWizardPage;
  meshPage: MeshPage;
  namespaceDetailPage: NamespaceDetailPage;
  namespacesPage: NamespacesPage;
  overviewPage: OverviewPage;
  scaledDownDeployment: DemoDeployment;
  serviceDetailsPage: ServiceDetailsPage;
  servicesPage: ServicesPage;
  sidebarPage: SidebarPage;
  workloadDetailsPage: WorkloadDetailsPage;
  workloadsPage: WorkloadsPage;
};

/**
 * Kiali page-object fixtures. Extend this as more POMs are migrated.
 */
export const test = base.extend<KialiFixtures>({
  aiChatbotPage: async ({ page }, use) => {
    await use(new AiChatbotPage(page));
  },
  appearancePage: async ({ page }, use) => {
    await use(new AppearancePage(page));
  },
  appDetailsPage: async ({ page }, use) => {
    await use(new AppDetailsPage(page));
  },
  appsPage: async ({ page }, use) => {
    await use(new AppsPage(page));
  },
  demoToScaleDown: [undefined, { option: true }],
  graphPage: async ({ page }, use) => {
    await use(new GraphPage(page));
  },
  istioConfigPage: async ({ page }, use) => {
    await use(new IstioConfigPage(page));
  },
  istioConfigWizardPage: async ({ page }, use) => {
    await use(new IstioConfigWizardPage(page));
  },
  k8sRoutingWizardPage: async ({ page }, use) => {
    await use(new K8sRoutingWizardPage(page));
  },
  meshPage: async ({ page }, use) => {
    await use(new MeshPage(page));
  },
  namespaceDetailPage: async ({ page }, use) => {
    await use(new NamespaceDetailPage(page));
  },
  namespacesPage: async ({ page }, use) => {
    await use(new NamespacesPage(page));
  },
  overviewPage: async ({ page }, use) => {
    await use(new OverviewPage(page));
  },
  scaledDownDeployment: [
    async ({ demoToScaleDown }, use) => {
      if (!demoToScaleDown) {
        throw new Error('Set demoToScaleDown with test.use() before requesting scaledDownDeployment');
      }
      await withScaledDownDemoDeployment(demoToScaleDown, use);
    },
    { timeout: 60_000 }
  ],
  serviceDetailsPage: async ({ page }, use) => {
    await use(new ServiceDetailsPage(page));
  },
  servicesPage: async ({ page }, use) => {
    await use(new ServicesPage(page));
  },
  sidebarPage: async ({ page }, use) => {
    await use(new SidebarPage(page));
  },
  workloadDetailsPage: async ({ page }, use) => {
    await use(new WorkloadDetailsPage(page));
  },
  workloadsPage: async ({ page }, use) => {
    await use(new WorkloadsPage(page));
  }
});

export { expect } from '@playwright/test';
