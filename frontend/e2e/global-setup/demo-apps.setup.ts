import { test as setup } from '@playwright/test';
import { ensureDemoApp, type DemoApp } from '../utils/demoApps';

setup('prepare required demo app', async () => {
  const testInfo = setup.info();
  const app = testInfo.project.metadata.demoApp as DemoApp;
  try {
    await ensureDemoApp(app);
  } catch (error) {
    // Preserve per-test recovery and let tests that do not need this demo run.
    const description = `Could not prepare ${app} before the suite: ${error}`;
    testInfo.annotations.push({ type: 'demo setup warning', description });
    console.warn(description);
  }
});
