import { test as setup } from '@playwright/test';
import { prepareDemoApp } from '../utils/demoApps';

setup('prepare required demo app', async () => {
  await prepareDemoApp(setup.info().project.metadata.demoApp);
});
